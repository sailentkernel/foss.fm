package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/historyimport"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func TestMain(m *testing.M) {
	if handled, err := historyimport.RunSQLiteWorker(os.Args[1:], os.Stdout); handled {
		if err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func TestFileAndNavidromeHistoryShareOneAccountStore(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, handler := accountHandler(t, &now)
	alice := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("importer"), nil, nil, 201))
	bob := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("other-listener"), nil, nil, 201))
	upload := func(format, body string, session *http.Cookie, status int) *httptest.ResponseRecorder {
		return uploadHistory(t, handler, format, strings.NewReader(body), session, status)
	}

	const row = "Relay,Window,Evening Signal,\"18 Nov 2026, 21:18\"\n"
	upload("lastfm", row, nil, 401)
	upload("lastfm", row+"Another,Window,Tone,bad date\n", alice, 400)
	added := decode[store.ImportResult](t, upload("lastfm", row+row, alice, 200))
	if added.Added != 2 || added.Duplicates != 0 {
		t.Fatalf("unexpected first import: %+v", added)
	}
	retry := decode[store.ImportResult](t, upload("lastfm", row+row, alice, 200))
	if retry.Added != 0 || retry.Duplicates != 2 {
		t.Fatalf("repeat import did not preserve the original plays: %+v", retry)
	}
	other := accountRequest(t, handler, "GET", "/listens/recent", nil, bob, nil, 200)
	if len(decode[listenPage](t, other).Items) != 0 {
		t.Fatal("file import appeared in a different account")
	}
	const spotify = `[{"endTime":"2026-11-16 15:40","artistName":"Juniper Signal","trackName":"Soft Focus","msPlayed":183000}]`
	upload("spotify", spotify, alice, 200)
	plays := accountRequest(t, handler, "GET", "/listens/recent", nil, alice, nil, 200)
	var history listenPage
	if err := json.Unmarshal(plays.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Items) != 3 || history.Items[2].Title != "Soft Focus" ||
		history.Items[2].DurationSeconds == nil || *history.Items[2].DurationSeconds != 183 {
		t.Fatalf("unexpected combined history: %+v", history)
	}
	status := accountRequest(t, handler, "GET", "/history/status", nil, alice, nil, 200)
	if !strings.Contains(status.Body.String(), `"covered_from":"2026-11-16T00:00:00Z"`) {
		t.Fatalf("unexpected file history coverage: %s", status.Body)
	}

	token := issueListenBrainzToken(t, handler, alice)
	listenBrainzRequest(t, handler, "POST", "/1/submit-listens", token, listenSubmission("single",
		navidromeListen(now.Unix(), "Navidrome Fixture", map[string]any{"duration_ms": 218000})), 200)
	combined := accountRequest(t, handler, "GET", "/listens/recent", nil, alice, nil, 200)
	if err := json.Unmarshal(combined.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Items) != 4 || history.Items[0].Title != "Navidrome Fixture" || history.Items[3].Title != "Soft Focus" {
		t.Fatalf("file and receiver history were not combined: %+v", history.Items)
	}

	fixture := fmt.Sprintf(`{"version":"synthetic","scrobbles":[
		{"time":%d,"duration":180,"track":{"title":"NAVIDROME Fixture","artists":["Feature Artist","Fixture Artist"]}},
		{"time":%d,"duration":187,"track":{"title":"Soft Focus","artists":["Juniper Signal"]}},
		{"time":%d,"duration":164,"track":{"title":"New Signal","artists":["Relay","Juniper Signal"],"length":170,
			"album":{"albumtitle":"Synthetic Windows","artists":["Relay"]}}}
	]}`, now.Unix(), time.Date(2026, 11, 16, 15, 40, 0, 0, time.UTC).Unix(), now.Unix()+1)
	added = decode[store.ImportResult](t, upload("json", fixture, alice, 200))
	if added.Added != 1 || added.Duplicates != 2 {
		t.Fatalf("Maloja import should skip existing Spotify and receiver plays: %+v", added)
	}
	retry = decode[store.ImportResult](t, upload("maloja", fixture, alice, 200))
	if retry.Added != 0 || retry.Duplicates != 3 {
		t.Fatalf("Maloja retry should skip all existing plays: %+v", retry)
	}
	history = decode[listenPage](t, accountRequest(t, handler, "GET", "/listens/recent", nil, alice, nil, 200))
	if len(history.Items) != 5 {
		t.Fatalf("unexpected history after Maloja import: %+v", history.Items)
	}
	item := history.Items[0]
	if item.Title != "New Signal" || len(item.Artists) != 2 || item.Album == nil || *item.Album != "Synthetic Windows" ||
		item.DurationSeconds == nil || *item.DurationSeconds != 164 || item.TrackLengthSeconds == nil || *item.TrackLengthSeconds != 170 {
		t.Fatalf("Maloja metadata was not preserved: %+v", item)
	}
}

func TestMalojaSQLiteBackupImportsOnlyMissingScrobbles(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the SQLite import worker requires Linux")
	}
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, handler := accountHandler(t, &now)
	session := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("backup-listener"), nil, nil, 201))
	token := issueListenBrainzToken(t, handler, session)
	listenBrainzRequest(t, handler, "POST", "/1/submit-listens", token, listenSubmission("single",
		navidromeListen(now.Unix()-300, "Morning Signal", map[string]any{"duration_ms": 180000})), 200)

	path := filepath.Join(t.TempDir(), "malojadb.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), `
		CREATE TABLE scrobbles (timestamp INTEGER PRIMARY KEY, duration INTEGER, track_id INTEGER);
		CREATE TABLE tracks (id INTEGER PRIMARY KEY, title TEXT, length INTEGER, album_id INTEGER);
		CREATE TABLE artists (id INTEGER PRIMARY KEY, name TEXT);
		CREATE TABLE trackartists (id INTEGER PRIMARY KEY, track_id INTEGER, artist_id INTEGER);
		CREATE TABLE albums (id INTEGER PRIMARY KEY, albtitle TEXT);
		CREATE TABLE albumartists (id INTEGER PRIMARY KEY, album_id INTEGER, artist_id INTEGER);
		CREATE VIEW backup_metadata AS SELECT 'fixture' AS name;
		INSERT INTO artists VALUES (1, 'Fixture Artist'), (2, 'Feature Artist'), (3, 'Album Artist');
		INSERT INTO albums VALUES (1, 'Backup Album');
		INSERT INTO tracks VALUES (1, 'MORNING SIGNAL', 194, 1), (2, 'Paper Current', NULL, NULL);
		INSERT INTO trackartists VALUES (1, 1, 1), (2, 1, 2), (3, 2, 1);
		INSERT INTO albumartists VALUES (1, 1, 3);
		INSERT INTO scrobbles VALUES (?1, 184, 1), (?1 + 200, 183, 1), (?1 + 290, NULL, 2);
	`, now.Unix()-300); err != nil {
		t.Fatal(err)
	}
	upload := func(status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return uploadHistory(t, handler, "maloja_sqlite", bytes.NewReader(body), session, status)
	}

	// A valid early row must not be imported when a later scrobble is corrupt.
	if _, err := db.ExecContext(t.Context(), "INSERT INTO scrobbles VALUES (?, NULL, 999)", now.Unix()-1); err != nil {
		t.Fatal(err)
	}
	upload(400)
	if _, err := db.ExecContext(t.Context(), "DELETE FROM scrobbles WHERE track_id = 999"); err != nil {
		t.Fatal(err)
	}
	if got := decode[store.ImportResult](t, upload(200)); got.Added != 2 || got.Duplicates != 1 {
		t.Fatalf("first backup import = %+v, want 2 added and 1 duplicate", got)
	}
	if got := decode[store.ImportResult](t, upload(200)); got.Added != 0 || got.Duplicates != 3 {
		t.Fatalf("repeated backup import = %+v, want 0 added and 3 duplicates", got)
	}

	history := decode[listenPage](t, accountRequest(t, handler, "GET", "/listens/recent", nil, session, nil, 200))
	if len(history.Items) != 3 {
		t.Fatalf("got %d plays, want 3", len(history.Items))
	}
	latest, repeat, original := history.Items[0], history.Items[1], history.Items[2]
	if latest.Title != "Paper Current" || latest.Album != nil || latest.DurationSeconds != nil || latest.TrackLengthSeconds != nil {
		t.Fatalf("missing optional metadata was not preserved: %+v", latest)
	}
	if repeat.Title != "MORNING SIGNAL" || repeat.Album == nil || *repeat.Album != "Backup Album" ||
		!slices.Equal(repeat.Artists, []string{"Feature Artist", "Fixture Artist"}) ||
		!slices.Equal(repeat.AlbumArtists, []string{"Album Artist"}) ||
		repeat.DurationSeconds == nil || *repeat.DurationSeconds != 183 ||
		repeat.TrackLengthSeconds == nil || *repeat.TrackLengthSeconds != 194 {
		t.Fatalf("imported scrobble lost metadata: %+v", repeat)
	}
	if original.Title != "Morning Signal" || original.DurationSeconds != nil ||
		original.TrackLengthSeconds == nil || *original.TrackLengthSeconds != 180 {
		t.Fatalf("the duplicate changed the original play: %+v", original)
	}

	if _, err := db.ExecContext(t.Context(), `
		ALTER TABLE tracks RENAME TO backup_tracks;
		CREATE VIEW tracks AS SELECT * FROM backup_tracks;
	`); err != nil {
		t.Fatal(err)
	}
	upload(http.StatusBadRequest)
	if _, err := db.ExecContext(t.Context(), `
		DROP VIEW tracks;
		ALTER TABLE backup_tracks RENAME TO tracks;
	`); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(t.Context(), `
		WITH RECURSIVE seq(id) AS (SELECT 10 UNION ALL SELECT id + 1 FROM seq WHERE id < 75)
		INSERT INTO artists (id, name) SELECT id, 'Fixture Artist ' || id FROM seq;
		INSERT INTO trackartists (track_id, artist_id) SELECT 2, id FROM artists WHERE id >= 10;
	`); err != nil {
		t.Fatal(err)
	}
	upload(http.StatusRequestEntityTooLarge)
	if got := decode[listenPage](t, accountRequest(t, handler, "GET", "/listens/recent", nil, session, nil, 200)); len(got.Items) != 3 {
		t.Fatalf("backup beyond the credit limit changed history: %+v", got)
	}
}

func uploadHistory(t *testing.T, handler http.Handler, format string, body io.Reader, session *http.Cookie, status int) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest("POST", testOrigin+"/api/v1/history/import?format="+format, body)
	request.Header.Set("Content-Type", "application/octet-stream")
	request.Header.Set("Origin", testOrigin)
	if session != nil {
		request.AddCookie(session)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != status {
		t.Fatalf("upload returned %d, want %d: %s", response.Code, status, response.Body)
	}
	return response
}
