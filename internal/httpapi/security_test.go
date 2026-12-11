package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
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
