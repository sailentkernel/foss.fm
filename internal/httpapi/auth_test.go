package httpapi

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/accounts"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
)

const testPassword = "only a synthetic test passphrase"
const testOrigin = "https://viewer.example"

func accountHandler(t *testing.T, now *time.Time) (*viewer.Accounts, http.Handler) {
	t.Helper()
	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.10.0.0/24")}
	app, err := viewer.OpenAccounts(t.Context(), cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	h := api{accounts: app, protection: newProtection(cfg), now: func() time.Time { return *now }}
	return app, h.handler(nil)
}

func accountRequest(t *testing.T, h http.Handler, method, path string, payload any,
	cookie *http.Cookie, configure func(*http.Request), want int) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, testOrigin+"/api/v1"+path, bytes.NewReader(body))
	if payload != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", testOrigin)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if configure != nil {
		configure(r)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, r)
	if response.Code != want {
		t.Fatalf("%s %s status = %d, want %d, response: %s", method, path, response.Code, want, response.Body)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("account response may be cached")
	}
	return response
}

func credentialsFor(username string) map[string]string {
	return map[string]string{"username": username, "password": testPassword}
}

func cookieFrom(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d session cookies", len(cookies))
	}
	return cookies[0]
}

func TestAccountSessionLifecycle(t *testing.T) {
	now := time.Date(2026, 11, 16, 11, 0, 0, 0, time.UTC)
	_, h := accountHandler(t, &now)
	for _, path := range []string{"/settings", "/auth/session", "/listens/recent", "/stats/overview", "/sync/status", "/artwork/image", "/auth/avatar"} {
		accountRequest(t, h, "GET", path, nil, nil, nil, 401)
	}
	foreign := func(r *http.Request) { r.Header.Set("Origin", "http://viewer.example") }
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, foreign, 403)
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("a' OR 1=1"), nil, nil, 400)
	shortPassword := map[string]string{"username": "Listener", "password": "tune789"}
	accountRequest(t, h, "POST", "/auth/register", shortPassword, nil, nil, 400)
	listenerCredentials := map[string]string{"username": "Listener", "password": "tune7890"}
	created := accountRequest(t, h, "POST", "/auth/register", listenerCredentials, nil, nil, 201)
	first := cookieFrom(t, created)
	if first.Name != "__Host-viewer_session" || first.Domain != "" || first.Path != "/" || !first.Secure ||
		!first.HttpOnly || first.SameSite != http.SameSiteLaxMode || first.MaxAge != 30*86400 ||
		!first.Expires.Equal(now.Add(accounts.SessionLifetime)) || strings.Contains(created.Body.String(), first.Value) {
		t.Fatalf("unexpected session cookie attributes or token returned in JSON")
	}
	if got := created.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'none'") {
		t.Fatalf("missing security header: %q", got)
	}
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 409)
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("a' OR 1=1"), nil, nil, 401)
	wrong := credentialsFor("listener")
	wrong["password"] = "incorrect password"
	badName := accountRequest(t, h, "POST", "/auth/login", credentialsFor("unknown"), nil, nil, 401)
	badPass := accountRequest(t, h, "POST", "/auth/login", wrong, nil, nil, 401)
	if badName.Body.String() != badPass.Body.String() {
		t.Fatal("login reveals whether the username exists")
	}
	accountRequest(t, h, "GET", "/auth/session", nil, first, nil, 200)
	logged := accountRequest(t, h, "POST", "/auth/login", listenerCredentials, first, nil, 200)
	second := cookieFrom(t, logged)
	if first.Value == second.Value {
		t.Fatal("login reused an existing token")
	}
	accountRequest(t, h, "GET", "/auth/session", nil, first, nil, 401)
	accountRequest(t, h, "POST", "/auth/logout", map[string]string{}, second,
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, 403)
	accountRequest(t, h, "GET", "/auth/session", nil, second, nil, 200)
	logout := accountRequest(t, h, "POST", "/auth/logout", map[string]string{}, second, nil, 204)
	if cookieFrom(t, logout).MaxAge >= 0 {
		t.Fatal("logout did not clear the browser cookie")
	}
	accountRequest(t, h, "GET", "/auth/session", nil, second, nil, 401)
	expiring := cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", listenerCredentials, nil, nil, 200))
	now = now.Add(accounts.SessionLifetime - time.Second)
	accountRequest(t, h, "GET", "/auth/session", nil, expiring, nil, 200)
	now = now.Add(time.Second)
	accountRequest(t, h, "GET", "/auth/session", nil, expiring, nil, 401)
}

func TestAccountHistoryAndAvatarIsolation(t *testing.T) {
	now := time.Date(2026, 11, 16, 11, 0, 0, 0, time.UTC)
	app, h := accountHandler(t, &now)
	alex := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("alex"), nil, nil, 201))
	sam := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("sam"), nil, nil, 201))
	start := "2026-11-16"
	firstInterval, secondInterval := 300, 3600
	settings := settingsInput{URL: "https://synthetic-music.example", Timezone: "UTC", StartDate: &start, SyncInterval: &firstInterval,
		BasicAuth: &maloja.Credentials{Username: "synthetic-upstream-user", Password: "synthetic-upstream-secret"}}
	first := accountRequest(t, h, "PUT", "/settings", settings, alex, nil, 200)
	settings.SyncInterval, settings.BasicAuth = &secondInterval, nil
	second := accountRequest(t, h, "PUT", "/settings", settings, sam, nil, 200)
	var firstSettings, secondSettings settingsResponse
	if err := json.Unmarshal(first.Body.Bytes(), &firstSettings); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(second.Body.Bytes(), &secondSettings); err != nil {
		t.Fatal(err)
	}
	if firstSettings.StartDate != nil || secondSettings.StartDate != nil ||
		firstSettings.SourceID == secondSettings.SourceID || firstSettings.SyncIntervalSeconds != firstInterval ||
		secondSettings.SyncIntervalSeconds != secondInterval {
		t.Fatal("accounts shared their source identifiers or sync preferences")
	}
	if !firstSettings.HasBasicAuth || secondSettings.HasBasicAuth || strings.Contains(first.Body.String(), "synthetic-upstream-") {
		t.Fatal("Maloja credentials were disclosed or shared")
	}
	settings.SyncInterval = nil
	preserved := accountRequest(t, h, "PUT", "/settings", settings, alex, nil, 200)
	if !strings.Contains(preserved.Body.String(), `"sync_interval_seconds":300`) {
		t.Fatal("an omitted interval overwrote the saved interval")
	}
	profile, err := app.Store.Profile(t.Context(), "alex")
	if err != nil {
		t.Fatal(err)
	}
	v, release, err := app.Acquire(t.Context(), profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	source, unpin := v.Active()
	defer unpin()
	day := now.Truncate(24 * time.Hour)
	window := store.Window{Kind: "initial", From: day, Until: day, Start: day.Unix(), End: now.Unix()}
	if err := source.DB.SavePendingWindow(t.Context(), window); err != nil {
		t.Fatal(err)
	}
	if err := source.DB.CommitWindow(t.Context(), window, []store.ListenInput{
		{PlayedAtUnix: now.Unix() - 60, Title: "Synthetic Listening Row", Artists: []string{"Fixture Artist"}},
	}, now.Unix()); err != nil {
		t.Fatal(err)
	}
	own := accountRequest(t, h, "GET", "/listens/recent", nil, alex, nil, 200)
	other := accountRequest(t, h, "GET", "/listens/recent", nil, sam, nil, 200)
	if !strings.Contains(own.Body.String(), "Synthetic Listening Row") || !strings.Contains(other.Body.String(), `"items":[]`) {
		t.Fatal("a private listen failed to stay in the owner's history")
	}
	accountRequest(t, h, "GET", "/auth/session", nil, sam,
		func(r *http.Request) { r.Header.Set("X-Viewer-Account", "alex") }, 401)
	accountRequest(t, h, "PUT", "/auth/profile", map[string]string{"bio": strings.Repeat("ø", 501)}, alex, nil, 400)
	accountRequest(t, h, "PUT", "/auth/profile", map[string]string{"bio": "  Synthetic profile bio  "}, alex, nil, 200)
	ownProfile := accountRequest(t, h, "GET", "/auth/session", nil, alex, nil, 200)
	otherProfile := accountRequest(t, h, "GET", "/auth/session", nil, sam, nil, 200)
	if !strings.Contains(ownProfile.Body.String(), `"bio":"Synthetic profile bio"`) ||
		!strings.Contains(otherProfile.Body.String(), `"bio":""`) {
		t.Fatal("the bio was not saved privately")
	}
	accountRequest(t, h, "GET", "/auth/avatar?username=alex", nil, sam, nil, 400)
	accountRequest(t, h, "GET", "/auth/avatar", nil, sam, nil, 404)
	accountRequest(t, h, "PUT", "/auth/avatar", map[string][]byte{"image_base64": []byte("<svg/>")}, alex, nil, 400)
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, h, "PUT", "/auth/avatar", map[string][]byte{"image_base64": picture.Bytes()}, alex, nil, 200)
	avatar := accountRequest(t, h, "GET", "/auth/avatar", nil, alex, nil, 200)
	if avatar.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected avatar content type: %s", avatar.Header().Get("Content-Type"))
	}
	accountRequest(t, h, "GET", "/auth/avatar", nil, sam, nil, 404)
	accountRequest(t, h, "PUT", "/auth/avatar", map[string]string{"image_base64": ""}, alex, nil, 200)
	accountRequest(t, h, "GET", "/auth/avatar", nil, alex, nil, 404)

	settings.URL = "http://169.254.169.254"
	accountRequest(t, h, "PUT", "/settings", settings, sam, nil, 400)
	accountRequest(t, h, "POST", "/settings/test", map[string]string{"source_url": settings.URL}, sam, nil, 400)
}

func TestRegistrationBudgetSharedAcrossTrustedProxies(t *testing.T) {
	now := time.Date(2026, 11, 16, 11, 2, 0, 0, time.UTC)
	app, h := accountHandler(t, &now)
	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.20.0.0/24")}
	second := (api{accounts: app, protection: newProtection(cfg), now: func() time.Time { return now }}).handler(nil)
	proxy := func(peer, forwarded string) func(*http.Request) {
		return func(r *http.Request) {
			r.TLS = nil
			r.RemoteAddr = peer
			r.Header.Set("X-Forwarded-For", forwarded)
			r.Header.Set("X-Forwarded-Proto", "https")
		}
	}
	for _, name := range []string{"tune-a", "tune-b", "tune-c", "tune-d", "tune-e"} {
		accountRequest(t, h, "POST", "/auth/register", credentialsFor(name), nil,
			proxy("10.10.0.1:12345", "198.51.100.43"), 201)
	}
	limited := accountRequest(t, second, "POST", "/auth/register", credentialsFor("tune-f"), nil,
		proxy("10.20.0.1:34567", "203.0.113.1, 198.51.100.43, 10.20.0.2"), 429)
	if limited.Header().Get("Retry-After") == "" {
		t.Fatal("rate-limited requests need Retry-After")
	}
	accountRequest(t, second, "POST", "/auth/register", credentialsFor("tune-f"), nil,
		proxy("10.20.0.1:34567", "198.51.100.44"), 201)
	accountRequest(t, second, "POST", "/auth/register", credentialsFor("tune-g"), nil,
		proxy("198.51.100.50:34567", "198.51.100.44"), 403)
	now = now.Add(15 * time.Minute)
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("tune-g"), nil,
		proxy("10.10.0.1:12345", "198.51.100.43"), 201)
}
