package httpapi

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/viewer"
)

func TestActivityLogSamplesAnonymousRequestErrors(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	app, h := accountHandler(t, &now)
	accountRequest(t, h, "GET", "/missing", nil, nil, nil, 404)
	accountRequest(t, h, "GET", "/also-missing", nil, nil, nil, 404)
	logs, err := app.Store.Logs(t.Context(), math.MaxInt64)
	if err != nil || len(logs) != 1 || logs[0].Event != "not_found" {
		t.Fatalf("anonymous errors in first window: %+v, %v", logs, err)
	}
	now = now.Add(time.Minute)
	accountRequest(t, h, "GET", "/missing", nil, nil, nil, 404)
	logs, err = app.Store.Logs(t.Context(), math.MaxInt64)
	if err != nil || len(logs) != 2 || logs[0].Event != "not_found" {
		t.Fatalf("anonymous errors after next window opens: %+v, %v", logs, err)
	}
}

func TestAdminSettingsPreserveOmittedOptions(t *testing.T) {
	now := time.Now()
	app, h := accountHandler(t, &now)
	if err := app.Store.ConfigureAdmin(t.Context(), "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	admin := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))
	save := func(input map[string]bool) accounts.ServerSettings {
		t.Helper()
		return decode[accounts.ServerSettings](t, accountRequest(t, h, "PUT", "/admin/settings", input, admin, nil, 200))
	}

	for _, online := range []bool{true, false} {
		save(map[string]bool{
			"registration_open": true, "background_paused": false,
			"online_artwork": online, "ldap_access_checks": !online,
		})
		// Older clients send only the original two switches.
		partial := map[string]bool{"registration_open": false, "background_paused": true}
		got := save(partial)
		if got.RegistrationOpen || !got.BackgroundPaused || got.OnlineArtwork != online ||
			got.LDAPAccessChecks == nil || *got.LDAPAccessChecks != !online {
			t.Fatalf("partial update with online_artwork=%t returned %+v", online, got)
		}
		if unchanged := save(partial); unchanged.OnlineArtwork != online || unchanged.LDAPAccessChecks == nil || *unchanged.LDAPAccessChecks != !online {
			t.Fatal("a repeated save lost the current settings")
		}
		want := 202
		if !online {
			want = 409
		}
		accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, want)
	}
	logs := accountRequest(t, h, "GET", "/admin/logs", nil, admin, nil, 200).Body.String()
	if strings.Count(logs, `"server_settings_changed"`) != 4 {
		t.Fatal("expected one audit entry per actual change")
	}
}

func TestAdminSavesOnlyChangedSwitches(t *testing.T) {
	now := time.Now()
	app, h := accountHandler(t, &now)
	if err := app.Store.ConfigureAdmin(t.Context(), "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	admin := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))
	accountRequest(t, h, "PUT", "/admin/settings", map[string]bool{}, admin, nil, 400)
	for _, change := range []map[string]bool{
		{"registration_open": false}, {"ldap_access_checks": false}, {"online_artwork": true}, {"background_paused": true},
	} {
		accountRequest(t, h, "PUT", "/admin/settings", change, admin, nil, 200)
	}
	got := decode[accounts.ServerSettings](t, accountRequest(t, h, "GET", "/admin/settings", nil, admin, nil, 200))
	if got.RegistrationOpen || !got.BackgroundPaused || !got.OnlineArtwork || got.LDAPAccessChecks == nil || *got.LDAPAccessChecks {
		t.Fatalf("an unrelated save reverted a setting: %+v", got)
	}
}

func TestAdminModerationAndSettings(t *testing.T) {
	now := time.Now().UTC()
	app, h := accountHandler(t, &now)
	if err := app.Store.ConfigureAdmin(t.Context(), "Operator", testPassword); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("operator"), nil, nil, 409)
	roleClaim := map[string]any{"username": "fake-operator", "password": testPassword, "is_admin": true}
	accountRequest(t, h, "POST", "/auth/register", roleClaim, nil, nil, 400)
	member := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	admin := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))

	for _, path := range []string{"/admin/accounts", "/admin/settings", "/admin/logs", "/admin/artwork"} {
		accountRequest(t, h, "GET", path, nil, nil, nil, 401)
		accountRequest(t, h, "GET", path, nil, member, nil, 403)
	}
	accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, nil, nil, 401)
	accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, member, nil, 403)
	accountRequest(t, h, "DELETE", "/admin/artwork", nil, member, nil, 403)
	accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, 409)
	settings := map[string]bool{"registration_open": false, "background_paused": true, "online_artwork": true}
	accountRequest(t, h, "PUT", "/admin/settings", settings, member, nil, 403)
	accountRequest(t, h, "PUT", "/admin/settings", settings, admin, func(r *http.Request) {
		r.Header.Set("Origin", "https://elsewhere.example")
	}, 403)

	listeners := accountRequest(t, h, "GET", "/admin/accounts?prefix=list", nil, admin, nil, 200).Body.String()
	if !strings.Contains(listeners, `"username":"listener"`) || strings.Contains(listeners, "operator") {
		t.Fatalf("account prefix results: %s", listeners)
	}
	ban := map[string]any{"username": "listener", "banned": true}
	accountRequest(t, h, "PUT", "/admin/accounts", ban, member, nil, 403)
	accountRequest(t, h, "PUT", "/admin/accounts", map[string]any{"username": "operator", "banned": true}, admin, nil, 409)
	accountRequest(t, h, "PUT", "/admin/accounts", ban, admin, nil, 200)
	accountRequest(t, h, "GET", "/auth/session", nil, member, nil, 401)
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 401)
	ban["banned"] = false
	accountRequest(t, h, "PUT", "/admin/accounts", ban, admin, nil, 200)
	accountRequest(t, h, "GET", "/auth/session", nil, member, nil, 401)
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 200)

	accountRequest(t, h, "PUT", "/admin/settings", settings, admin, nil, 200)
	for range 2 {
		progress := decode[accounts.ArtworkBackfill](t, accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, 202))
		if progress.LibrariesToScan != 2 {
			t.Fatalf("expected one scan per active library: %+v", progress)
		}
	}
	if job, err := app.Store.ClaimArtwork(t.Context(), now); err != nil || job.AccountID != "" {
		t.Fatalf("bulk scan bypassed the background pause: %+v, %v", job, err)
	}
	stopped := decode[accounts.ArtworkBackfill](t, accountRequest(t, h, "DELETE", "/admin/artwork", nil, admin, nil, 200))
	if !stopped.Paused || stopped.LibrariesToScan != 2 {
		t.Fatalf("stopping the fetch did not preserve the pending libraries: %+v", stopped)
	}
	resumed := decode[accounts.ArtworkBackfill](t, accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, 202))
	if resumed.Paused || resumed.ScanID != stopped.ScanID || resumed.LibrariesToScan != 2 {
		t.Fatalf("resuming the fetch changed the scan: %+v", resumed)
	}
	fresh := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 200))
	if saved := decode[settingsResponse](t, accountRequest(t, h, "PUT", "/settings",
		map[string]any{"timezone": "Europe/Helsinki", "online_artwork": false}, fresh, nil, 200)); !saved.OnlineArtwork {
		t.Fatal("a listener changed the instance artwork setting")
	}
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("another-member"), nil, nil, 403)
	accountRequest(t, h, "GET", "/secret-path?secret_query", nil, admin, nil, 404)
	logs := accountRequest(t, h, "GET", "/admin/logs", nil, admin, nil, 200).Body.String()
	for _, event := range []string{"account_banned", "account_unbanned", "server_settings_changed", "sign_in", "not_found"} {
		if !strings.Contains(logs, event) {
			t.Errorf("activity log missing %s", event)
		}
	}
	for _, private := range []string{testPassword, admin.Value, member.Value, "secret-path", "secret_query"} {
		if strings.Contains(logs, private) {
			t.Fatal("activity log contains sensitive request data")
		}
	}
}

func TestAdminAndErrorDocuments(t *testing.T) {
	now := time.Now().UTC()
	app, _ := accountHandler(t, &now)
	if err := app.Store.ConfigureAdmin(t.Context(), "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	_, member, err := app.Store.Register(t.Context(), "listener", testPassword, "", now)
	if err != nil {
		t.Fatal(err)
	}
	_, admin, err := app.Store.Login(t.Context(), "operator", testPassword, "", now)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<meta name="viewer-page-status" content="200"><div id="root"></div>`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	h := New(app, cfg, Assets(dir))

	for _, test := range []struct {
		path     string
		token    string
		want     int
		metadata string
	}{
		{"/", "", 200, "200"},
		{"/missing/path", "", 404, "404"},
		{"/admin", "", 401, "401"},
		{"/admin", member, 403, "403"},
		{"/admin/", admin, 200, "200"},
	} {
		r := httptest.NewRequest("GET", testOrigin+test.path, nil)
		if test.token != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-viewer_session", Value: test.token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.want || !strings.Contains(w.Body.String(), `content="`+test.metadata+`"`) ||
			w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("GET %s = %d, body %q, want %d and page metadata", test.path, w.Code, w.Body.String(), test.want)
		}
	}
}

func TestAccountDeletionRevokesAccessAndRemovesHistory(t *testing.T) {
	now := time.Now().UTC()
	app, h := accountHandler(t, &now)
	ctx := t.Context()
	if err := app.Store.ConfigureAdmin(ctx, "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	admin := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))
	member := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	profile, err := app.Store.Profile(ctx, "listener")
	if err != nil {
		t.Fatal(err)
	}
	path := app.Store.HistoryPath(profile.ID)
	token := issueListenBrainzToken(t, h, member)
	accountRequest(t, h, "GET", "/listens/recent", nil, member, nil, 200)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	body := map[string]string{"username": "listener", "confirmation": "listener"}
	accountRequest(t, h, "DELETE", "/admin/accounts", body, member, nil, 403)
	accountRequest(t, h, "DELETE", "/auth/account", map[string]string{"confirmation": "wrong"}, member, nil, 400)
	accountRequest(t, h, "DELETE", "/admin/accounts", body, admin, nil, 204)
	accountRequest(t, h, "GET", "/auth/session", nil, member, nil, 401)
	validation := listenBrainzRequest(t, h, "GET", "/1/validate-token", token, nil, 200)
	if !strings.Contains(validation.Body.String(), `"valid":false`) {
		t.Fatal("deleted account receiver token still validates")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("deleted account history is still on disk: %v", err)
	}
	if _, release, err := app.Acquire(ctx, profile.ID); err == nil {
		release()
		t.Fatal("acquired history after account deletion")
	}

	self := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	removed := accountRequest(t, h, "DELETE", "/auth/account", map[string]string{"confirmation": "listener"}, self, nil, 204)
	if cookie := cookieFrom(t, removed); cookie.MaxAge >= 0 {
		t.Fatal("self-deletion did not clear the browser cookie")
	}
	accountRequest(t, h, "GET", "/auth/session", nil, self, nil, 401)

	accountRequest(t, h, "DELETE", "/auth/account", map[string]string{"confirmation": "operator"}, admin, nil, 204)
	if err := app.Store.ConfigureAdmin(ctx, "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 401)
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("operator"), nil, nil, 409)
}

func TestAdminArtworkControlsRunAndResumePersistentWorker(t *testing.T) {
	cfg := setupConfig(t)
	cfg.PublicOrigin, cfg.AdminUsername, cfg.AdminPassword = testOrigin, "operator", testPassword
	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	firstCall := make(chan struct{})
	canceled := make(chan struct{})
	var requests atomic.Int64
	original := http.DefaultTransport
	http.DefaultTransport = artworkRoundTripper(func(req *http.Request) (*http.Response, error) {
		if requests.Add(1) == 1 {
			close(firstCall)
			<-req.Context().Done()
			close(canceled)
			return nil, req.Context().Err()
		}
		data := []byte(`{"search":[]}`)
		switch req.URL.Hostname() {
		case "musicbrainz.org":
			data = []byte(`{"count":0,"artists":[]}`)
		case "coverartarchive.org":
			data = cover.Bytes()
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })
	open := func() (*viewer.Accounts, http.Handler) {
		t.Helper()
		app, err := viewer.OpenAccounts(t.Context(), cfg, true)
		if err != nil {
			t.Fatal(err)
		}
		api := api{accounts: app, protection: newProtection(cfg), now: time.Now}
		return app, api.handler(nil)
	}
	app, h := open()
	defer func() { app.Close() }()
	admin := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))
	sourceID := decode[settingsResponse](t, accountRequest(t, h, "GET", "/settings", nil, admin, nil, 200)).SourceID
	token := issueListenBrainzToken(t, h, admin)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", token,
		listenSubmission("single", navidromeListen(time.Now().Unix()-1, "Synthetic Track", map[string]any{
			"artist_names": []string{"Fixture Artist"},
		})), 200)
	rows := decode[listenPage](t, accountRequest(t, h, "GET", "/listens/recent", nil, admin, nil, 200))
	lookup := map[string]any{"source_id": sourceID, "album_listen_ids": []string{rows.Items[0].ID}}
	savedCover := func() artworkItem {
		t.Helper()
		result := accountRequest(t, h, "POST", "/artwork/lookup", lookup, admin, nil, 200)
		return decode[struct{ Albums map[string]artworkItem }](t, result).Albums[rows.Items[0].ID]
	}
	settings := func(online, backgroundPaused bool) {
		t.Helper()
		accountRequest(t, h, "PUT", "/admin/settings", accounts.ServerSettings{
			RegistrationOpen: true, OnlineArtwork: online, BackgroundPaused: backgroundPaused,
		}, admin, nil, 200)
	}
	accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, 409)
	if item := savedCover(); item.State != "disabled" || item.ImageURL != nil {
		t.Fatalf("disabled lookups should serve local state: %+v", item)
	}
	settings(true, true)
	initial := decode[accounts.ArtworkBackfill](t, accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, 202))
	accountRequest(t, h, "DELETE", "/admin/artwork", nil, admin, nil, 200)
	app.Close()

	app, h = open()
	settings(true, false)
	progress := func() accounts.ArtworkBackfill {
		t.Helper()
		return decode[accounts.ArtworkBackfill](t, accountRequest(t, h, "GET", "/admin/artwork", nil, admin, nil, 200))
	}
	if status := progress(); !status.Paused || status.ScanID != initial.ScanID || status.LibrariesToScan != 1 || requests.Load() != 0 {
		t.Fatalf("paused scan should survive restart: %+v, requests=%d", status, requests.Load())
	}
	resumed := decode[accounts.ArtworkBackfill](t, accountRequest(t, h, "POST", "/admin/artwork", struct{}{}, admin, nil, 202))
	if resumed.ScanID != initial.ScanID || resumed.Paused {
		t.Fatalf("resume started a new scan: %+v", resumed)
	}
	select {
	case <-firstCall:
	case <-time.After(7 * time.Second):
		t.Fatal("resumed queue did not reach a provider")
	}
	settings(false, false)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("turning online artwork off did not cancel the provider request")
	}
	if requests.Load() != 1 {
		t.Fatal("disabled worker continued to other providers")
	}
	settings(true, false)
	deadline := time.Now().Add(8 * time.Second)
	for {
		status := progress()
		if status.Missing > 0 && status.Ready > 0 && status.Pending == 0 {
			if status.ScanID != initial.ScanID || status.ProviderIssue != "" || status.Retrying != 0 {
				t.Fatalf("unexpected completed scan: %+v", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("reenabling artwork did not complete the scan: %+v", status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	settings(false, false)
	if item := savedCover(); item.ImageURL == nil || item.State != "ready" {
		t.Fatalf("disabling online artwork hid the saved cover: %+v", item)
	}
}

type artworkRoundTripper func(*http.Request) (*http.Response, error)

func (f artworkRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
