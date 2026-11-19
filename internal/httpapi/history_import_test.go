package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
)

func TestFileHistoryImportAndSourceSwitch(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	app, handler := accountHandler(t, &now)
	alice := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("importer"), nil, nil, 201))
	bob := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/register", credentialsFor("other-listener"), nil, nil, 201))
	upload := func(format, body string, session *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest("POST", testOrigin+"/api/v1/history/import?format="+format, strings.NewReader(body))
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
	readSettings := func(response *httptest.ResponseRecorder) settingsResponse {
		t.Helper()
		var settings settingsResponse
		if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
			t.Fatal(err)
		}
		return settings
	}
	readImport := func(response *httptest.ResponseRecorder) (store.ImportResult, settingsResponse) {
		t.Helper()
		var body struct {
			store.ImportResult
			Settings settingsResponse `json:"settings"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.ImportResult, body.Settings
	}
	selectSource := func(kind string, session *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		return accountRequest(t, handler, "PUT", "/history/source", map[string]string{"source": kind}, session, nil, status)
	}

	const row = "Relay,Window,Evening Signal,\"18 Nov 2026, 21:18\"\n"
	upload("lastfm", row, nil, 401)
	upload("lastfm", row+"Another,Window,Tone,bad date\n", alice, 400)
	selectSource("files", alice, 400)
	added, available := readImport(upload("lastfm", row+row, alice, 200))
	if added.Added != 2 || added.Duplicates != 0 || available.Configured || !available.HasFiles {
		t.Fatalf("unexpected first import: %+v %+v", added, available)
	}
	retry, _ := readImport(upload("lastfm", row+row, alice, 200))
	if retry.Added != 0 || retry.Duplicates != 2 {
		t.Fatalf("repeat import did not preserve the original plays: %+v", retry)
	}
	files := readSettings(selectSource("files", alice, 200))
	if files.SourceKind != "files" || files.SourceID == "" || files.URL != "" || files.HasMaloja {
		t.Fatalf("unexpected imported library: %+v", files)
	}
	selectSource("files", bob, 400)
	accountRequest(t, handler, "GET", "/listens/recent", nil, bob, nil, 409)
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
	status := accountRequest(t, handler, "GET", "/sync/status", nil, alice, nil, 200)
	if !strings.Contains(status.Body.String(), `"covered_from":"2026-11-16T00:00:00Z"`) ||
		!strings.Contains(status.Body.String(), `"backfill_pending":false`) {
		t.Fatalf("unexpected file history coverage: %s", status.Body)
	}
	accountRequest(t, handler, "POST", "/sync/run", struct{}{}, alice, nil, 409)

	remote := readSettings(accountRequest(t, handler, "PUT", "/settings",
		settingsInput{URL: "https://music.fixture", Timezone: "UTC"}, alice, nil, 200))
	if remote.SourceKind != "maloja" || remote.SourceID == files.SourceID || !remote.HasFiles {
		t.Fatalf("unexpected new Maloja source: %+v", remote)
	}
	if active := readSettings(selectSource("files", alice, 200)); active.SourceID != files.SourceID || !active.HasMaloja {
		t.Fatalf("did not reopen the same imported history: %+v", active)
	}
	profile, err := app.Store.Profile(t.Context(), "importer")
	if err != nil {
		t.Fatal(err)
	}
	cfg := setupConfig(t)
	cfg.DatabasePath = app.Store.HistoryPath(profile.ID)
	reopened, err := viewer.Open(t.Context(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if active := reopened.CurrentHistory(); active.Kind != "files" || !active.HasMaloja || !active.HasFiles {
		t.Errorf("imported history was not restored on restart: %+v", active)
	}
	reopened.Close()
	if active := readSettings(selectSource("maloja", alice, 200)); active.SourceID != remote.SourceID || active.URL != remote.URL {
		t.Fatalf("did not restore the previous Maloja settings: %+v", active)
	}
}
