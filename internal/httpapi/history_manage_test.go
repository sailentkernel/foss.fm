package httpapi

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHistoryCorrectionsAreAccountScopedAndSurviveRetries(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, handler := accountHandler(t, &now)
	alice := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("history-owner"), nil, nil, 201))
	bob := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("history-other"), nil, nil, 201))
	token := issueListenBrainzToken(t, handler, alice)
	original := navidromeListen(now.Unix(), "Original Track", map[string]any{"duration_played_ms": 180400, "duration_ms": 219400})
	submit := func() {
		listenBrainzRequest(t, handler, "POST", "/1/submit-listens", token, listenSubmission("single", original), 200)
	}
	submit()
	file := fmt.Sprintf(`{"version":"synthetic","scrobbles":[{"time":%d,"track":{"title":"File Track","artists":["File Artist"]}}]}`, now.Unix()-60)
	importFile := func() {
		uploadHistory(t, handler, "maloja", strings.NewReader(file), alice, http.StatusOK)
	}
	importFile()
	recent := func() []listen {
		return decode[listenPage](t, accountRequest(t, handler, "GET", "/listens/recent", nil, alice, nil, 200)).Items
	}
	before := recent()
	path := "/history/listen?id=" + before[0].ID
	correction := map[string]any{
		"title": "Corrected Track", "artists": []string{" Second Artist ", "Corrected Artist", "Second Artist"},
		"album": "Corrected Album", "album_artists": []string{"Album Artist"},
		"played_at": "2026-11-18T21:02:03+02:00", "duration_seconds": 120, "track_length_seconds": 219,
	}
	accountRequest(t, handler, "PUT", path, correction, nil, nil, 401)
	accountRequest(t, handler, "PUT", path, correction, bob, nil, 404)
	accountRequest(t, handler, "DELETE", path, nil, bob, nil, 404)
	revisionBefore := decode[historyStatus](t, accountRequest(t, handler, "GET", "/history/status", nil, alice, nil, 200)).Revision

	saved := decode[listen](t, accountRequest(t, handler, "PUT", path, correction, alice, nil, 200))
	if saved.ID != before[0].ID || saved.Title != "Corrected Track" || saved.PlayedAt != "2026-11-18T19:02:03Z" ||
		!slices.Equal(saved.Artists, []string{"Corrected Artist", "Second Artist"}) || saved.ReleaseMBID != "" ||
		saved.Album == nil || *saved.Album != "Corrected Album" || !slices.Equal(saved.AlbumArtists, []string{"Album Artist"}) ||
		saved.DurationSeconds == nil || *saved.DurationSeconds != 120 || saved.TrackLengthSeconds == nil || *saved.TrackLengthSeconds != 219 {
		t.Fatalf("unexpected corrected play: %+v", saved)
	}
	submit()
	if rows := recent(); len(rows) != 2 || rows[1].Title != saved.Title {
		t.Fatalf("retry should keep the corrected play and chronological ordering: %+v", rows)
	}
	oldArtist := decode[listenPage](t, accountRequest(t, handler, "GET", "/listens?artist=Fixture+Artist", nil, alice, nil, 200))
	newArtist := decode[listenPage](t, accountRequest(t, handler, "GET", "/listens?artist=Corrected+Artist", nil, alice, nil, 200))
	if len(oldArtist.Items) != 0 || len(newArtist.Items) != 1 {
		t.Fatal("correcting a play did not update its indexed artist credits")
	}
	statsPath := "/stats/overview?start_date=2026-11-18&end_date=2026-11-20"
	if got := decode[overview](t, accountRequest(t, handler, "GET", statsPath, nil, alice, nil, 200)).Totals; got.Plays != 2 || got.KnownDurationSeconds != 120 {
		t.Fatalf("unexpected totals after correction: %+v", got)
	}

	accountRequest(t, handler, "DELETE", path, nil, alice, nil, 204)
	accountRequest(t, handler, "DELETE", path, nil, alice, nil, 204)
	accountRequest(t, handler, "PUT", path, correction, alice, nil, 404)
	accountRequest(t, handler, "DELETE", "/history/listen?id="+before[1].ID, nil, alice, nil, 204)
	submit()
	importFile()
	if rows := recent(); len(rows) != 0 {
		t.Fatalf("a retry restored a deleted play: %+v", rows)
	}
	if got := decode[overview](t, accountRequest(t, handler, "GET", statsPath, nil, alice, nil, 200)).Totals; got.Plays != 0 {
		t.Fatalf("unexpected totals after deletion: %+v", got)
	}
	revisionAfter := decode[historyStatus](t, accountRequest(t, handler, "GET", "/history/status", nil, alice, nil, 200)).Revision
	if revisionAfter != revisionBefore+3 {
		t.Fatalf("data revision after one edit and two deletions = %d, want %d", revisionAfter, revisionBefore+3)
	}
}

func TestHistoryExportDownloadsAllMatchingPlays(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, handler := accountHandler(t, &now)
	alice := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("export-owner"), nil, nil, 201))
	bob := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("export-other"), nil, nil, 201))
	token := issueListenBrainzToken(t, handler, alice)
	const special = "=Special, \"Track\""
	var rows []map[string]any
	for i := range 105 {
		rows = append(rows, navidromeListen(now.Unix()-int64(i), "Track", nil))
	}
	rows = append(rows, navidromeListen(now.Add(-24*time.Hour).Unix(), special, nil))
	listenBrainzRequest(t, handler, "POST", "/1/submit-listens", token, listenSubmission("import", rows...), 200)

	const jsonPath = "/history/export?format=json"
	accountRequest(t, handler, "GET", jsonPath, nil, nil, nil, 401)
	accountRequest(t, handler, "GET", "/history/export?format=invalid", nil, alice, nil, 400)
	empty := decode[[]listen](t, accountRequest(t, handler, "GET", jsonPath, nil, bob, nil, 200))
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected an empty array for the other account, got %+v", empty)
	}
	response := accountRequest(t, handler, "GET", jsonPath, nil, alice, nil, 200)
	exported := decode[[]listen](t, response)
	if len(exported) != len(rows) || exported[0].PlayedAt != now.Format(time.RFC3339) || exported[len(exported)-1].Title != special {
		t.Fatalf("JSON export lost records or ordering: got %d records", len(exported))
	}
	if got := response.Header().Get("Content-Disposition"); got != `attachment; filename="listening-history.json"` {
		t.Fatalf("unexpected JSON attachment header: %q", got)
	}

	query := url.Values{
		"format": {"csv"}, "q": {"Special"}, "artist": {"Fixture Artist"},
		"start_date": {"2026-11-18"}, "end_date": {"2026-11-19"},
	}
	response = accountRequest(t, handler, "GET", "/history/export?"+query.Encode(), nil, alice, nil, 200)
	records, err := csv.NewReader(response.Body).ReadAll()
	if err != nil || len(records) != 2 || records[0][2] != "title" || records[1][2] != "'"+special ||
		records[1][3] != `["Feature Artist","Fixture Artist"]` {
		t.Fatalf("unexpected filtered CSV: %q (%v)", records, err)
	}
	if got := response.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("unexpected CSV content type: %q", got)
	}
}
