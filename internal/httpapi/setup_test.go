package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/config"
	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
	"github.com/sailentkernel/maloja-viewer/migrations"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func upstream(t *testing.T, handler fixtureTransport) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = handler
	t.Cleanup(func() { http.DefaultTransport = original })
}

func nativeReply(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

const readyMaloja = `{"versionstring":"3.2.6","db_status":{"healthy":true,"complete":true}}`

func setupConfig(t *testing.T) config.Config {
	return config.Config{
		DatabasePath: filepath.Join(t.TempDir(), "viewer.db"),
		SourceZone:   time.UTC, SyncInterval: 10 * time.Minute,
	}
}

func openViewer(t *testing.T, cfg config.Config, workers bool) *viewer.Viewer {
	t.Helper()
	v, err := viewer.Open(t.Context(), cfg, workers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v
}

func sendJSON(t *testing.T, h http.Handler, method, path string, input any, want int) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	h.ServeHTTP(result, r)
	if result.Code != want {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, result.Code, want, result.Body)
	}
	return result
}

func TestBlankSetupAndNativeConnection(t *testing.T) {
	var nativeCalls atomic.Int32
	upstream(t, func(r *http.Request) (*http.Response, error) {
		nativeCalls.Add(1)
		switch r.URL.Host {
		case "auth.fixture":
			return nativeReply(401, "private")
		case "offline.fixture":
			return nil, errors.New("synthetic transport failure")
		case "unready.fixture":
			return nativeReply(200, `{"versionstring":"3.2.6","db_status":{"healthy":false,"complete":true}}`)
		}
		switch r.URL.Path {
		case "/prefix/apis/mlj_1/serverinfo":
			return nativeReply(200, readyMaloja)
		case "/prefix/apis/mlj_1/scrobbles":
			if r.URL.Query().Get("perpage") != "1" || r.URL.Query().Has("from") {
				return nativeReply(400, "unexpected probe query")
			}
			if r.URL.Host == "invalid.fixture" {
				return nativeReply(200, `{"status":"ok","list":[null],"pagination":{"page":0,"perpage":1}}`)
			}
			return nativeReply(200, `{"status":"ok","list":[],"pagination":{"page":0,"perpage":1}}`)
		}
		return nativeReply(404, "unexpected native route")
	})
	v := openViewer(t, setupConfig(t), false)
	h := (api{viewer: v, now: time.Now}).handler(nil)
	if value := get[settingsResponse](t, h, "/settings"); value.Configured || value.Timezone != "UTC" || value.SyncIntervalSeconds != 600 {
		t.Fatalf("unexpected first-launch settings %#v", value)
	}
	get[map[string]string](t, h, "/health")
	if response := request(h, http.MethodGet, "/api/v1/listens/recent"); response.Code != 409 {
		t.Fatalf("expected setup_required, got %d", response.Code)
	}
	for _, tt := range []struct {
		host, code string
		status     int
	}{
		{"offline.fixture", "upstream_unavailable", 502},
		{"auth.fixture", "upstream_auth", 502},
		{"invalid.fixture", "upstream_contract", 502},
		{"unready.fixture", "upstream_not_ready", 503},
		{"empty.fixture", `"has_scrobbles":false`, 200},
	} {
		result := sendJSON(t, h, http.MethodPost, "/settings/test",
			map[string]string{"source_url": "http://" + tt.host + "/prefix/"}, tt.status)
		if !strings.Contains(result.Body.String(), tt.code) {
			t.Fatalf("%s: %s", tt.host, result.Body)
		}
	}
	blocked := httptest.NewRequest("POST", "http://viewer.fixture/api/v1/settings/test",
		strings.NewReader(`{"source_url":"http://empty.fixture/prefix"}`))
	blocked.Header.Set("Content-Type", "application/json")
	blocked.Header.Set("Origin", "https://different.fixture")
	res := httptest.NewRecorder()
	h.ServeHTTP(res, blocked)
	if res.Code != 403 || nativeCalls.Load() != 7 {
		t.Fatalf("cross-origin probe not blocked: %d, calls %d", res.Code, nativeCalls.Load())
	}
	sendJSON(t, h, "PUT", "/settings", settingsInput{URL: "http://empty.fixture/prefix", Timezone: "Bad/Zone"}, 400)
	secret := "private-password"
	result := sendJSON(t, h, "PUT", "/settings", settingsInput{URL: "https://admin:" + secret + "@empty.fixture", Timezone: "UTC"}, 400)
	if strings.Contains(result.Body.String(), secret) {
		t.Fatal("server echoed a credential embedded in an invalid URL")
	}
}

func waitStatus(t *testing.T, h http.Handler, ready func(syncStatus) bool) syncStatus {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		status := get[syncStatus](t, h, "/sync/status")
		if ready(status) {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatalf("sync did not reach expected state: %+v", status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSetupImportManualRetryBackfillAndSourceIsolation(t *testing.T) {
	zone := time.FixedZone("+02:00", 7200)
	today := calendar.Date(time.Now(), zone)
	oldest, weekStart, previousDay := today.AddDate(0, 0, -16), today.AddDate(0, 0, -7), today.AddDate(0, 0, -1)
	at := func(day time.Time) int64 { return calendar.Boundary(day, zone).Unix() }
	type fixtureListen struct {
		at    int64
		title string
	}
	var phase atomic.Int32
	manual, backfill := make(chan struct{}), make(chan struct{})
	upstream(t, func(r *http.Request) (*http.Response, error) {
		state := phase.Load()
		if strings.HasSuffix(r.URL.Path, "/serverinfo") {
			if state == 2 {
				return nativeReply(503, "synthetic outage")
			}
			return nativeReply(200, readyMaloja)
		}
		q := r.URL.Query()
		start, err := time.Parse("2006/01/02", q.Get("from"))
		if err != nil {
			return nativeReply(400, "missing source-local start")
		}
		end, _ := time.Parse("2006/01/02", q.Get("until"))
		var block <-chan struct{}
		if state == 1 {
			block = manual
		}
		if state == 3 && start.Before(weekStart) {
			block = backfill
		}
		if block != nil {
			select {
			case <-block:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		recent := "Paper Satellites"
		if state > 0 {
			recent = "Paper Satellites (Edit)"
		}
		fixture := []fixtureListen{
			{at(today), "Opening Signal"},
			{at(previousDay) + 30, recent},
			{at(weekStart) + 30, "Quiet Relay"},
			{at(oldest) + 30, "Cinder Circuit"},
		}
		rows := make([]map[string]any, 0)
		for _, row := range fixture {
			if row.at >= at(start) && row.at < at(end.AddDate(0, 0, 1)) {
				rows = append(rows, map[string]any{"time": row.at, "track": map[string]any{
					"title": row.title, "artists": []string{"Glass Harbor"},
					"album": map[string]any{"albumtitle": "Folded Maps", "artists": []string{"Glass Harbor"}},
				}})
			}
		}
		page, _ := strconv.Atoi(q.Get("page"))
		perPage, _ := strconv.Atoi(q.Get("perpage"))
		payload, _ := json.Marshal(map[string]any{"status": "ok", "list": rows, "pagination": map[string]int{"page": page, "perpage": perPage}})
		return nativeReply(200, string(payload))
	})
	cfg := setupConfig(t)
	v := openViewer(t, cfg, true)
	h := (api{viewer: v, now: time.Now}).handler(nil)
	settings := settingsInput{URL: "http://music.fixture/", Timezone: "+02:00"}
	cutoff := instant(time.Now().Unix())
	sendJSON(t, h, "PUT", "/settings", settings, 200)
	first := waitStatus(t, h, func(s syncStatus) bool {
		return s.State == "idle" && s.Revision >= 1 && s.Coverage.To != nil && *s.Coverage.To >= cutoff
	})
	if first.ImportStartAt != instant(at(weekStart)) || *first.Coverage.From != first.ImportStartAt || first.BackfillPending {
		t.Fatalf("default coverage missed a completed date: %+v", first)
	}
	query := "?start_date=" + weekStart.Format(calendar.DateLayout) + "&end_date=" + today.Format(calendar.DateLayout) + "&timezone=%2B02:00"
	daily := get[activity](t, h, "/stats/activity"+query)
	if len(daily.Days) != 7 || slices.ContainsFunc(daily.Days, func(day activityDay) bool { return day.ScanStatus != "scanned" }) ||
		daily.Days[0].Plays == nil || *daily.Days[0].Plays != 1 {
		t.Fatalf("not all seven completed dates are scanned: %+v", daily.Days)
	}
	if time.Now().Unix() > at(today) && *first.Coverage.To <= instant(at(today)) {
		t.Fatal("default import omitted elapsed time today")
	}
	phase.Store(1)
	sendJSON(t, h, "POST", "/sync/run", struct{}{}, 202)
	sendJSON(t, h, "POST", "/sync/run", struct{}{}, 409)
	waitStatus(t, h, func(s syncStatus) bool { return s.State == "syncing" && s.ActiveWindow != nil })
	close(manual)
	updated := waitStatus(t, h, func(s syncStatus) bool { return s.State == "idle" && s.Revision > first.Revision })
	page := get[listenPage](t, h, "/listens/recent")
	if !slices.ContainsFunc(page.Items, func(item listen) bool { return item.Title == "Paper Satellites (Edit)" }) {
		t.Fatalf("manual sync did not apply the upstream edit: %+v", page.Items)
	}
	phase.Store(2)
	sendJSON(t, h, "POST", "/sync/run", struct{}{}, 202)
	failed := waitStatus(t, h, func(s syncStatus) bool { return s.State == "error" && s.RetryAt != nil })
	if failed.Revision != updated.Revision || get[listenPage](t, h, "/listens/recent").Items[0].ID != page.Items[0].ID {
		t.Fatal("failed sync changed committed history")
	}
	phase.Store(3)
	old := oldest.Format(calendar.DateLayout)
	settings.StartDate = &old
	sendJSON(t, h, "PUT", "/settings", settings, 200)
	waitStatus(t, h, func(s syncStatus) bool {
		return s.BackfillPending && s.Coverage.From != nil && s.ActiveWindow != nil && s.ActiveWindow.Kind == "backfill"
	})
	if rows := get[listenPage](t, h, "/listens/recent").Items; len(rows) != len(page.Items) {
		t.Fatal("a blocked backfill hid recent history")
	}
	close(backfill)
	full := waitStatus(t, h, func(s syncStatus) bool { return !s.BackfillPending && s.State == "idle" })
	if *full.Coverage.From != instant(at(oldest)) {
		t.Fatal("backfill did not reach the chosen date")
	}
	v.Close()

	v = openViewer(t, cfg, false)
	h = (api{viewer: v, now: time.Now}).handler(nil)
	if saved := get[settingsResponse](t, h, "/settings"); saved.SourceID != first.SourceID || saved.StartDate == nil || *saved.StartDate != old {
		t.Fatalf("settings did not survive restart: %+v", saved)
	}
	fullPage := get[listenPage](t, h, "/listens/recent")
	for _, next := range []settingsInput{
		{URL: settings.URL, Timezone: "UTC"},
		{URL: "http://other.fixture", Timezone: settings.Timezone},
	} {
		sendJSON(t, h, "PUT", "/settings", next, 200)
		if result := get[listenPage](t, h, "/listens/recent"); len(result.Items) != 0 {
			t.Fatalf("another source inherited history: %+v", result.Items)
		}
	}
	// Keep the second source selected through a restart, then switch back.
	v.Close()
	v = openViewer(t, cfg, false)
	h = (api{viewer: v, now: time.Now}).handler(nil)
	if saved := get[settingsResponse](t, h, "/settings"); saved.URL != "http://other.fixture" {
		t.Fatalf("source selection did not survive restart: %+v", saved)
	}
	sendJSON(t, h, "PUT", "/settings", settings, 200)
	if result := get[listenPage](t, h, "/listens/recent"); len(result.Items) != len(fullPage.Items) || *result.Coverage.From != *fullPage.Coverage.From {
		t.Fatal("switching back did not recover the original database")
	}
}

func TestUpgradeVersionOneAndLocalArtwork(t *testing.T) {
	cfg := setupConfig(t)
	cfg.MalojaURL, _ = url.Parse("https://private.fixture/prefix")
	cfg.BasicUser, cfg.BasicPassword = "fixture-operator", "synthetic-private-password"
	today := calendar.Date(time.Now(), time.UTC)
	legacyFloor := today.AddDate(0, 0, -6).Unix()
	first := store.ListenInput{
		PlayedAtUnix: legacyFloor + 45, Title: "Paper Satellites", Artists: []string{"Glass Harbor"},
	}
	album := "Folded Maps"
	first.Album = &album
	key := first.Identity() + ".1"
	db, err := sql.Open("sqlite", cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := migrations.Files.ReadFile("00001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range []struct {
		statement string
		args      []any
	}{
		{string(legacy), nil}, {"PRAGMA user_version = 1", nil},
		{"INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at, covered_from, covered_to, last_success_at) VALUES (1, ?, 'UTC', ?, ?, ?, ?)",
			[]any{cfg.MalojaURL.String(), legacyFloor, legacyFloor, today.Unix(), today.Unix()}},
		{"INSERT INTO listens (id, played_at_epoch, title, artists_json, album) VALUES (?, ?, ?, ?, ?)",
			[]any{key, first.PlayedAtUnix, first.Title, `["Glass Harbor"]`, album}},
		{"INSERT INTO listen_artists VALUES (?, ?)", []any{key, "Glass Harbor"}},
	} {
		if _, err := db.Exec(migration.statement, migration.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upstream(t, func(r *http.Request) (*http.Response, error) {
		user, pass, hasAuth := r.BasicAuth()
		known := strings.HasPrefix(r.URL.Path, "/prefix/")
		if known && (user != cfg.BasicUser || pass != cfg.BasicPassword) || !known && hasAuth {
			return nativeReply(403, "unexpected authentication")
		}
		if strings.HasSuffix(r.URL.Path, "/serverinfo") {
			return nativeReply(200, readyMaloja)
		}
		return nativeReply(200, `{"status":"ok","list":[],"pagination":{"page":0,"perpage":1}}`)
	})
	v := openViewer(t, cfg, false)
	h := (api{viewer: v, now: time.Now}).handler(nil)
	saved := get[settingsResponse](t, h, "/settings")
	if !saved.Configured || saved.URL != cfg.MalojaURL.String() || saved.Timezone != "UTC" || saved.OnlineArt ||
		strings.Contains(request(h, "GET", "/api/v1/settings").Body.String(), cfg.BasicPassword) {
		t.Fatalf("incorrect upgrade settings %+v", saved)
	}
	for _, testURL := range []string{saved.URL, "https://private.fixture/other"} {
		sendJSON(t, h, "POST", "/settings/test", map[string]string{"source_url": testURL}, 200)
	}
	upgraded := get[syncStatus](t, h, "/sync/status")
	if !upgraded.BackfillPending || upgraded.ImportStartAt != instant(today.AddDate(0, 0, -7).Unix()) {
		t.Fatalf("legacy date gap still present: %+v", upgraded)
	}
	if page := get[listenPage](t, h, "/listens/recent"); len(page.Items) != 1 || page.Items[0].ID != key {
		t.Fatalf("upgrade changed rows: %+v", page.Items)
	}
	input := map[string]any{"source_id": saved.SourceID, "album_listen_ids": []string{key}, "artists": []string{"Glass Harbor"}}
	getArt := func() artworkItem {
		t.Helper()
		var body struct{ Albums map[string]artworkItem }
		response := sendJSON(t, h, "POST", "/artwork/lookup", input, 200)
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Albums[key]
	}
	item := getArt()
	if item.State != "disabled" || item.Key == "" || item.ImageURL != nil {
		t.Fatalf("expected a local editable placeholder: %+v", item)
	}
	pixels := new(bytes.Buffer)
	if err := png.Encode(pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	sendJSON(t, h, "PUT", "/artwork/override", map[string]any{"source_id": saved.SourceID, "key": item.Key, "action": "upload", "image_base64": pixels.Bytes()}, 204)
	uploaded := getArt()
	if uploaded.Mode != "local" || uploaded.ImageURL == nil {
		t.Fatalf("upload not served: %+v", uploaded)
	}
	res := request(h, "GET", *uploaded.ImageURL)
	if res.Code != 200 || res.Header().Get("Content-Type") != "image/png" || !bytes.Equal(res.Body.Bytes(), pixels.Bytes()) {
		t.Fatal("cached art endpoint did not serve the uploaded image")
	}
	v.Close()
	cfg.MalojaURL, cfg.BasicUser, cfg.BasicPassword = nil, "", ""
	v = openViewer(t, cfg, false)
	h = (api{viewer: v, now: time.Now}).handler(nil)
	if after := getArt(); after.Mode != "local" || after.ImageURL == nil {
		t.Fatalf("local override did not survive restart: %+v", after)
	}
	sendJSON(t, h, "PUT", "/artwork/override", map[string]any{"source_id": saved.SourceID, "key": item.Key, "action": "hide"}, 204)
	if hidden := getArt(); hidden.State != "hidden" || hidden.ImageURL != nil || request(h, "GET", *uploaded.ImageURL).Code != 404 {
		t.Fatalf("hide did not clear the thumbnail: %+v", hidden)
	}
}

func TestAutomaticImportUsesTheFirstAvailablePlay(t *testing.T) {
	today := calendar.Date(time.Now(), time.UTC)
	oldest := today.AddDate(0, 0, -2)
	playedAt := oldest.Unix() + 30
	upstream(t, func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		switch {
		case strings.HasSuffix(r.URL.Path, "/serverinfo"):
			return nativeReply(200, readyMaloja)
		case strings.HasSuffix(r.URL.Path, "/tracks"):
			return nativeReply(200, `{"status":"ok","list":[]}`)
		case q.Get("reverse") == "no" || q.Get("from") == oldest.Format("2006/01/02"):
			return nativeReply(200, `{"status":"ok","pagination":{"page":0,"perpage":`+q.Get("perpage")+
				`},"list":[{"time":`+strconv.FormatInt(playedAt, 10)+
				`,"track":{"title":"Synthetic First Play","artists":["Fixture Artist"]}}]}`)
		default:
			return nativeReply(200, `{"status":"ok","list":[],"pagination":{"page":0,"perpage":`+q.Get("perpage")+`}}`)
		}
	})
	v := openViewer(t, setupConfig(t), true)
	h := (api{viewer: v, now: time.Now}).handler(nil)
	sendJSON(t, h, "PUT", "/settings", settingsInput{URL: "http://auto.fixture", Timezone: "UTC"}, 200)
	status := waitStatus(t, h, func(s syncStatus) bool {
		return s.State == "idle" && s.Coverage.From != nil
	})
	floor := instant(oldest.Unix())
	if status.ImportStartAt != floor || *status.Coverage.From != floor || status.BackfillPending {
		t.Fatalf("import did not start at the first source-local day: %+v", status)
	}
	if result := get[listenPage](t, h, "/listens/recent"); len(result.Items) != 1 || result.Items[0].Title != "Synthetic First Play" {
		t.Fatalf("the first play was not imported: %+v", result)
	}
}
