package httpapi

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/viewer"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	readDeadline time.Time
}

func (w *deadlineRecorder) SetReadDeadline(deadline time.Time) error {
	w.readDeadline = deadline
	return nil
}

func TestPublicRequestsDoNotUseSignedInSlots(t *testing.T) {
	now := time.Now()
	app, local := accountHandler(t, &now)
	if err := app.Store.ConfigureAdmin(t.Context(), "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	admin := cookieFrom(t, accountRequest(t, local, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))
	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	protection := newProtection(cfg)
	handler := api{accounts: app, now: func() time.Time { return now }, protection: protection}.handler(nil)

	for range cap(protection.credentials) {
		protection.credentials <- struct{}{}
	}
	for range cap(protection.publicRequests) {
		protection.publicRequests <- struct{}{}
	}
	started := time.Now()
	response := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	login := httptest.NewRequest(http.MethodPost, testOrigin+"/api/v1/auth/login", strings.NewReader("{}"))
	handler.ServeHTTP(response, login)
	if response.Code != http.StatusServiceUnavailable || response.readDeadline.Before(started) ||
		response.readDeadline.After(time.Now().Add(3*time.Second)) {
		t.Fatalf("sign-in returned %d with deadline %v", response.Code, response.readDeadline)
	}
	accountRequest(t, handler, "GET", "/profiles/view?username=operator", nil, nil, nil, 503)
	accountRequest(t, handler, "GET", "/admin/settings", nil, admin, nil, 200)
	accountRequest(t, handler, "GET", "/auth/session", nil, admin, nil, 200)
}

func TestListenBrainzReceiverRequiresHTTPSOutsideAllowedPeers(t *testing.T) {
	now := time.Now()
	app, local := accountHandler(t, &now)
	member := cookieFrom(t, accountRequest(t, local, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	key := issueListenBrainzToken(t, local, member)
	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.10.0.0/24")}
	cfg.ListenBrainzHTTP = []netip.Prefix{netip.MustParsePrefix("10.10.0.0/24"), netip.MustParsePrefix("192.168.10.23/32")}
	handler := New(app, cfg, nil)

	for _, test := range []struct {
		name, scheme, peer, proto, forwardedFor string
		want                                    int
	}{
		{name: "direct HTTPS", scheme: "https", peer: "203.0.113.1", want: 200},
		{name: "external HTTP", scheme: "http", peer: "203.0.113.1", want: 403},
		{name: "spoofed HTTPS", scheme: "http", peer: "203.0.113.1", proto: "https", want: 403},
		{name: "trusted HTTPS proxy", scheme: "http", peer: "10.10.0.1", proto: "https", want: 200},
		{name: "trusted HTTP proxy", scheme: "http", peer: "10.10.0.1", proto: "http", forwardedFor: "192.168.10.23", want: 403},
		{name: "direct allowed HTTP", scheme: "http", peer: "192.168.10.23", want: 200},
		{name: "neighbor HTTP", scheme: "http", peer: "192.168.10.24", want: 403},
		{name: "loopback in production", scheme: "http", peer: "127.0.0.1", want: 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, test.scheme+"://viewer.example/1/validate-token", nil)
			request.RemoteAddr = test.peer + ":12345"
			request.Header.Set("Authorization", "Token "+key)
			if test.proto != "" {
				request.Header.Set("X-Forwarded-Proto", test.proto)
			}
			if test.forwardedFor != "" {
				request.Header.Set("X-Forwarded-For", test.forwardedFor)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.want, response.Body)
			}
			if test.want == 200 && !decode[struct{ Valid bool }](t, response).Valid {
				t.Fatalf("receiver rejected the key: %s", response.Body)
			}
		})
	}
}

func TestDashboardHTTPOrigins(t *testing.T) {
	cfg := setupConfig(t)
	for _, test := range []struct {
		origin, host, peer string
		allowed            bool
	}{
		{"", "localhost:8080", "127.0.0.1", true},
		{"", "127.0.0.1:8080", "172.18.0.1", true},
		{"", "[::1]:8080", "::1", true},
		{"", "localhost.evil.example", "127.0.0.1", false},
		{"", "192.168.1.2:8080", "192.168.1.3", false},
		{"http://[fd12::1]:8080", "[fd12::1]:8080", "fd12::2", true},
		{"http://100.64.0.2", "100.64.0.2", "100.127.1.1", true},
		{"http://music.lan", "music.lan", "10.0.0.3", true},
		{"http://music.lan", "music.lan", "203.0.113.1", false},
		{"http://music.lan", "music.lan.evil.org", "10.0.0.3", false},
		{"http://music.lan", "music.lan@evil.org", "10.0.0.3", false},
		{"http://music.lan", "music.lan:9000", "10.0.0.3", false},
	} {
		cfg.PublicOrigin = test.origin
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = test.host
		r.RemoteAddr = net.JoinHostPort(test.peer, "1234")
		if got := newProtection(cfg).originFor(r); (got != "") != test.allowed {
			t.Errorf("%+v: got %q", test, got)
		}
	}
}

func TestLANSessionAndNavidrome(t *testing.T) {
	now := time.Now()
	cfg := setupConfig(t)
	cfg.PublicOrigin = "http://192.168.1.2:8081"
	cfg.ListenBrainzHTTP = []netip.Prefix{netip.MustParsePrefix("172.18.0.5/32"), netip.MustParsePrefix("100.65.0.1/32")}
	open := func() *viewer.Accounts {
		app, err := viewer.OpenAccounts(t.Context(), cfg, false)
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := open()
	defer func() { app.Close() }()
	h := New(app, cfg, nil)
	lan := func(r *http.Request) {
		r.TLS = nil
		r.Host = "192.168.1.2:8081"
		r.RemoteAddr = "192.168.1.3:5678"
		r.Header.Set("Origin", cfg.PublicOrigin)
	}
	credentials := credentialsFor("listener")
	created := accountRequest(t, h, "POST", "/auth/register", credentials, nil, lan, 201)
	c := cookieFrom(t, created)
	if c.Name != "viewer_session" || c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*86400 || created.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("unexpected HTTP cookie or HSTS")
	}
	app.Close()
	app = open()
	h = New(app, cfg, nil)
	accountRequest(t, h, "GET", "/auth/session", nil, c, lan, 200)
	for _, origin := range []string{"null", "https://192.168.1.2:8081", "http://other.lan"} {
		accountRequest(t, h, "POST", "/auth/logout", nil, c, func(r *http.Request) { lan(r); r.Header.Set("Origin", origin) }, 403)
	}
	accountRequest(t, h, "POST", "/auth/logout", nil, c, func(r *http.Request) { lan(r); r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403)
	cleared := cookieFrom(t, accountRequest(t, h, "POST", "/auth/logout", map[string]string{}, c, lan, 204))
	if cleared.Name != c.Name || cleared.MaxAge >= 0 || cleared.Secure {
		t.Fatal("HTTP logout failed")
	}
	accountRequest(t, h, "GET", "/auth/session", nil, c, lan, 401)
	c = cookieFrom(t, accountRequest(t, h, "POST", "/auth/login", credentials, nil, lan, 200))
	settings := decode[settingsResponse](t, accountRequest(t, h, "GET", "/settings", nil, c, lan, 200))
	if settings.ListenBrainzURL != cfg.PublicOrigin+"/1/" {
		t.Fatal(settings.ListenBrainzURL)
	}
	key := decode[struct{ Token string }](t, accountRequest(t, h, "POST", "/listenbrainz/token", nil, c, lan, 201)).Token
	row := navidromeListen(now.Unix()-60, "LAN test track", nil)
	for _, test := range []struct {
		peer, token, forwarded string
		want                   int
	}{
		{"192.168.1.3", key, "", 403},
		{"172.18.0.6", key, "", 403},
		{"172.18.0.5", key, "192.168.1.3", 403},
		{"172.18.0.5", "", "", 401},
		{"172.18.0.5", "invalid", "", 401},
		{"172.18.0.5", key, "", 200},
		{"100.65.0.1", key, "", 200},
	} {
		direct := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.TLS = nil
			r.RemoteAddr = test.peer + ":5678"
			if test.forwarded != "" {
				r.Header.Set("X-Forwarded-For", test.forwarded)
			}
			h.ServeHTTP(w, r)
		})
		listenBrainzRequest(t, direct, "POST", "/1/submit-listens", test.token, listenSubmission("single", row), test.want)
	}
	if !strings.Contains(accountRequest(t, h, "GET", "/listens/recent", nil, c, lan, 200).Body.String(), "LAN test track") {
		t.Fatal("missing scrobble")
	}
}
