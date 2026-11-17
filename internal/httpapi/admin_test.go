package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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

	for _, path := range []string{"/admin/accounts", "/admin/settings", "/admin/logs"} {
		accountRequest(t, h, "GET", path, nil, nil, nil, 401)
		accountRequest(t, h, "GET", path, nil, member, nil, 403)
	}
	settings := map[string]bool{"registration_open": false, "background_paused": true}
	accountRequest(t, h, "PUT", "/admin/settings", settings, member, nil, 403)
	accountRequest(t, h, "PUT", "/admin/settings", settings, admin, func(r *http.Request) {
		r.Header.Set("Origin", "https://elsewhere.example")
	}, 403)

	accounts := accountRequest(t, h, "GET", "/admin/accounts?prefix=list", nil, admin, nil, 200).Body.String()
	if !strings.Contains(accounts, `"username":"listener"`) || strings.Contains(accounts, "operator") {
		t.Fatalf("account prefix results: %s", accounts)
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
