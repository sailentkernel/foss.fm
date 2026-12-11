package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return value
}

func issueListenBrainzToken(t *testing.T, h http.Handler, cookie *http.Cookie) string {
	t.Helper()
	response := accountRequest(t, h, "POST", "/listenbrainz/token", nil, cookie, nil, 201)
	token := decode[struct{ Token string }](t, response).Token
	if token == "" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing token or no-store")
	}
	return token
}

func listenBrainzRequest(t *testing.T, h http.Handler, method, path, token string, value any, want int) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if value != nil {
		var err error
		body, err = json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, "https://viewer-internal"+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json; charset=UTF-8")
	if token != "" {
		r.Header.Set("Authorization", "Token "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	return w
}

func listenSubmission(kind string, listens ...map[string]any) map[string]any {
	return map[string]any{"listen_type": kind, "payload": listens}
}

func navidromeListen(at int64, title string, data map[string]any) map[string]any {
	info := map[string]any{
		"submission_client": "Navidrome", "submission_client_version": "v0.60.0",
		"artist_names": []string{"Fixture Artist", "Feature Artist", "Fixture Artist"},
		"release_mbid": "25de7a78-85a3-4858-ac40-a5049adaec97",
		"tracknumber":  4, "future_optional_field": map[string]string{"value": "kept"},
	}
	for key, value := range data {
		info[key] = value
	}
	row := map[string]any{
		"track_metadata": map[string]any{"artist_name": "Fixture Artist feat. Feature Artist",
			"track_name": title, "release_name": "Synthetic Album", "additional_info": info},
	}
	if at != 0 {
		row["listened_at"] = at
	}
	return row
}

func TestListenBrainzLinkSubmitRetryAndListeningTotals(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	app, h := accountHandler(t, &now)
	cookie := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	accountRequest(t, h, "POST", "/listenbrainz/token", nil, nil, nil, 401)
	accountRequest(t, h, "POST", "/listenbrainz/token", nil, cookie, func(r *http.Request) {
		r.Header.Set("Origin", "https://other.example")
	}, 403)
	token := issueListenBrainzToken(t, h, cookie)
	validate := func(value string, valid bool) {
		t.Helper()
		response := listenBrainzRequest(t, h, "GET", "/1/validate-token", value, nil, 200)
		result := decode[struct {
			Code     int
			Valid    bool
			Username string `json:"user_name"`
		}](t, response)
		if result.Code != 200 || result.Valid != valid || (result.Username == "listener") != valid {
			t.Fatal(response.Body.String())
		}
	}
	validate(token, true)
	validate(cookie.Value, false)
	listenBrainzRequest(t, h, "GET", "/1/validate-token", "", nil, 400)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", "", nil, 401)

	submit := func(kind string, items ...map[string]any) {
		t.Helper()
		response := listenBrainzRequest(t, h, "POST", "/1/submit-listens", token, listenSubmission(kind, items...), 200)
		if decode[listenBrainzSuccess](t, response).Status != "ok" {
			t.Error("the receiver did not acknowledge the listen")
		}
	}
	stats := func() totals {
		t.Helper()
		res := accountRequest(t, h, "GET", "/stats/overview?start_date=2026-11-18&end_date=2026-11-20&timezone=Europe%2FHelsinki", nil, cookie, nil, 200)
		return decode[overview](t, res).Totals
	}

	at := now.Add(-time.Hour).Unix()
	played := navidromeListen(at, "Measured Track", map[string]any{"duration_ms": 2_200_000, "duration_played_ms": 1_800_450})
	estimated := navidromeListen(at+8, "Navidrome Only Length", map[string]any{"duration_ms": 360_450})
	repeat := navidromeListen(at+2000, "Measured Track", map[string]any{"duration": 2200, "duration_played_ms": 1_800_450})
	unknown := navidromeListen(at-60, "Unknown Length", nil)
	zero := navidromeListen(at+10, "Zero Time", map[string]any{"duration": 210, "duration_played": 0})

	listenBrainzRequest(t, h, "POST", "/1/submit-listens", token,
		listenSubmission("import", estimated, navidromeListen(0, "Invalid Timestamp", nil)), 400)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", token, listenSubmission("single", played, repeat), 400)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", token, listenSubmission("import", navidromeListen(at, "Invalid Duration",
		map[string]any{"duration_played_ms": -1})), 400)
	if stats().Plays != 0 {
		t.Fatal("an invalid batch committed a listen")
	}

	submit("single", played)
	var retries sync.WaitGroup
	for range 8 {
		retries.Add(1)
		go func() {
			defer retries.Done()
			listenBrainzRequest(t, h, "POST", "/1/submit-listens", token, listenSubmission("single", played), 200)
		}()
	}
	retries.Wait()
	submit("import", repeat, estimated, unknown, zero)
	submit("import", unknown, repeat, zero, estimated)
	summary := stats()
	if summary.Plays != 5 || summary.KnownDurationSeconds != 3601 || summary.EstimatedDurationSeconds != 360 ||
		summary.PlaysWithDuration != 3 || summary.PlaysWithoutDuration != 2 || summary.PlaysWithEstimatedDuration != 1 {
		t.Fatalf("unexpected listening totals: %+v", summary)
	}
	recent := decode[listenPage](t, accountRequest(t, h, "GET", "/listens/recent", nil, cookie, nil, 200))
	if len(recent.Items) != 5 || recent.Items[0].PlayedAt != instant(at+2000) || recent.Items[0].ReleaseMBID == "" ||
		recent.Items[0].DurationSeconds == nil || *recent.Items[0].DurationSeconds != 1800 ||
		recent.Items[0].TrackLengthSeconds == nil || *recent.Items[0].TrackLengthSeconds != 2200 ||
		strings.Join(recent.Items[0].Artists, ",") != "Feature Artist,Fixture Artist" {
		t.Fatalf("missing metadata or mixed up elapsed versus full duration: %+v", recent.Items)
	}
	status := func() historyStatus {
		t.Helper()
		return decode[historyStatus](t, accountRequest(t, h, "GET", "/history/status", nil, cookie, nil, 200))
	}
	before := status()
	submit("single", estimated)
	if next := status(); next.Revision != before.Revision || next.Coverage.From == nil {
		t.Fatalf("a retry changed the checkpoint: %+v to %+v", before, next)
	}
	submit("import", estimated, estimated)
	submit("import", estimated, estimated)
	if got := stats(); got.Plays != 6 || got.EstimatedDurationSeconds != 721 {
		t.Fatalf("batch multiplicity was lost or inflated: %+v", got)
	}

	old := token
	token = issueListenBrainzToken(t, h, cookie)
	if old == token {
		t.Fatal("rotation returned the same token")
	}
	validate(token, true)
	validate(old, false)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", old, listenSubmission("single", played), 401)
	submit("single", played)
	if stats().Plays != 6 {
		t.Fatal("rotation reset deduplication")
	}
	accountRequest(t, h, "DELETE", "/listenbrainz/token", nil, cookie, nil, 204)
	validate(token, false)

	profile, err := app.Store.Profile(t.Context(), "listener")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), app.Store.HistoryPath(profile.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	persisted, err := db.ReadOverview(t.Context(), store.Bounds{Start: at - 100, End: now.Unix()})
	if err != nil || persisted.Totals.Plays != 6 || persisted.Totals.KnownDurationSeconds != 3601 {
		t.Fatalf("listens did not survive reopening SQLite: %+v, %v", persisted, err)
	}
}

func TestListenBrainzPlayingNowExpiresAndNeverCounts(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	_, h := accountHandler(t, &now)
	cookie := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	token := issueListenBrainzToken(t, h, cookie)
	submit := func(at int64, want int) *httptest.ResponseRecorder {
		t.Helper()
		return listenBrainzRequest(t, h, "POST", "/1/submit-listens?return_msid=true", token,
			listenSubmission("playing_now", navidromeListen(at, "Temporary Track", map[string]any{"duration": 2})), want)
	}
	submit(now.Unix(), 400)
	first := decode[listenBrainzSuccess](t, submit(0, 200))
	if first.Status != "ok" || !store.ValidMBID(first.RecordingMSID) || first != decode[listenBrainzSuccess](t, submit(0, 200)) {
		t.Fatalf("unexpected playing_now response: %+v", first)
	}
	read := func(want string) {
		t.Helper()
		response := listenBrainzRequest(t, h, "GET", "/1/user/listener/playing-now", token, nil, 200)
		if !strings.Contains(response.Body.String(), want) {
			t.Fatal(response.Body.String())
		}
	}
	read(`"playing_now":true`)
	read(`"future_optional_field":{"value":"kept"}`)
	listenBrainzRequest(t, h, "GET", "/1/user/other/playing-now", token, nil, 403)
	listenBrainzRequest(t, h, "POST", "/1/playing-now/delete", token, map[string]string{"client": "Other"}, 404)
	read(`"playing_now":true`)
	listenBrainzRequest(t, h, "POST", "/1/playing-now/delete", token, map[string]string{"client": "Navidrome"}, 200)
	read(`"count":0`)
	submit(0, 200)
	now = now.Add(2 * time.Second)
	read(`"count":0`)
	plays := decode[listenPage](t, accountRequest(t, h, "GET", "/listens/recent", nil, cookie, nil, 200))
	if len(plays.Items) != 0 || plays.Coverage.From != nil {
		t.Fatal("playing_now entered listening history")
	}
}

func TestListenBrainzTokenManagementIsAccountScoped(t *testing.T) {
	now := time.Now()
	_, h := accountHandler(t, &now)
	first := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("first-listener"), nil, nil, 201))
	second := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("second-listener"), nil, nil, 201))

	accountRequest(t, h, "GET", "/listenbrainz/token", nil, nil, nil, 401)
	active := func(cookie *http.Cookie, expected bool) {
		t.Helper()
		response := accountRequest(t, h, "GET", "/listenbrainz/token", nil, cookie, nil, 200)
		if body := response.Body.String(); body != fmt.Sprintf("{\"active\":%t}\n", expected) ||
			response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected token status: %q", body)
		}
	}
	active(first, false)
	active(second, false)
	firstToken := issueListenBrainzToken(t, h, first)
	active(first, true)
	active(second, false)
	secondToken := issueListenBrainzToken(t, h, second)
	if firstToken == secondToken {
		t.Fatal("API keys must be unique")
	}
	for token, owner := range map[string]string{firstToken: "first-listener", secondToken: "second-listener"} {
		response := listenBrainzRequest(t, h, "GET", "/1/validate-token", token, nil, 200)
		if got := decode[struct {
			Username string `json:"user_name"`
		}](t, response).Username; got != owner {
			t.Fatalf("token mapped to %q, want %q", got, owner)
		}
	}

	accountRequest(t, h, "DELETE", "/listenbrainz/token", nil, second, func(r *http.Request) {
		r.Header.Set("X-Viewer-Account", "first-listener")
	}, 401)
	active(first, true)
	accountRequest(t, h, "DELETE", "/listenbrainz/token", nil, second, nil, 204)
	active(first, true)
	active(second, false)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", secondToken, nil, 401)
}

func TestListenBrainzKeyListRevealAndDelete(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	_, h := accountHandler(t, &now)
	owner := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("key-owner"), nil, nil, 201))
	other := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("other-listener"), nil, nil, 201))
	const path = "/listenbrainz/tokens"
	const secret = path + "/secret"
	accountRequest(t, h, "GET", path, nil, nil, nil, 401)
	accountRequest(t, h, "POST", path, nil, owner, func(r *http.Request) {
		r.Header.Set("Origin", "https://other.example")
	}, 403)
	create := func() accounts.ListenBrainzKey {
		t.Helper()
		return decode[accounts.ListenBrainzKey](t, accountRequest(t, h, "POST", path, nil, owner, nil, 201))
	}
	first, second := create(), create()
	if first.ID == second.ID || first.CreatedAt == nil || !first.CreatedAt.Equal(now) {
		t.Fatal("created keys must have distinct IDs and a creation date")
	}
	list := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return accountRequest(t, h, "GET", path, nil, cookie, nil, 200)
	}
	if body := list(other).Body.String(); body != "[]\n" {
		t.Fatalf("other account's list: %q", body)
	}
	response := list(owner)
	if keys := decode[[]accounts.ListenBrainzKey](t, response); len(keys) != 2 || keys[0].ID != second.ID || keys[1].ID != first.ID {
		t.Fatal("the owner's list should contain both keys, newest first")
	}
	validate := func(token string, want bool) {
		t.Helper()
		result := listenBrainzRequest(t, h, "GET", "/1/validate-token", token, nil, 200)
		if got := decode[struct{ Valid bool }](t, result).Valid; got != want {
			t.Fatalf("token valid = %t, want %t", got, want)
		}
	}
	reveal := func(key accounts.ListenBrainzKey) string {
		t.Helper()
		result := accountRequest(t, h, "GET", secret+"?id="+key.ID, nil, owner, nil, 200)
		token := decode[struct{ Token string }](t, result).Token
		if len(key.Suffix) != 4 || !strings.HasSuffix(token, key.Suffix) || strings.Contains(response.Body.String(), token) {
			t.Fatal("token does not match the metadata-only list")
		}
		return token
	}
	accountRequest(t, h, "GET", secret+"?id="+first.ID, nil, nil, nil, 401)
	accountRequest(t, h, "GET", secret+"?id="+first.ID, nil, other, nil, 404)
	accountRequest(t, h, "DELETE", path+"?id="+first.ID, nil, other, nil, 204)
	firstToken, secondToken := reveal(first), reveal(second)
	validate(firstToken, true)
	validate(secondToken, true)
	for range 2 {
		accountRequest(t, h, "DELETE", path+"?id="+first.ID, nil, owner, nil, 204)
	}
	accountRequest(t, h, "GET", secret+"?id="+first.ID, nil, owner, nil, 404)
	validate(firstToken, false)
	validate(secondToken, true)
	if keys := decode[[]accounts.ListenBrainzKey](t, list(owner)); len(keys) != 1 || keys[0].ID != second.ID {
		t.Fatal("only the chosen key should disappear")
	}
}
