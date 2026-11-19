package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func TestFileAndNavidromeHistoryShareOneAccountStore(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, handler := accountHandler(t, &now)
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
}
