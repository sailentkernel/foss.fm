package httpapi

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/ldapauth"
)

type ldapAuthenticateFunc func(context.Context, string, string) ([]byte, error)

func (f ldapAuthenticateFunc) Authenticate(ctx context.Context, username, password string) ([]byte, error) {
	return f(ctx, username, password)
}

func (f ldapAuthenticateFunc) CheckAccess(context.Context, []byte) error {
	return nil
}

type ldapAccessFixture struct {
	ldapAuthenticateFunc
	check func([]byte) error
}

func (f ldapAccessFixture) CheckAccess(_ context.Context, id []byte) error {
	return f.check(id)
}

func TestOptionalLDAPSignIn(t *testing.T) {
	now := time.Now()
	app, localHandler := accountHandler(t, &now)
	accountRequest(t, localHandler, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 401)
	if err := app.Store.ConfigureAdmin(t.Context(), "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, localHandler, "POST", "/auth/register", credentialsFor("local"), nil, nil, 201)

	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	directoryID := []byte{0, 0x80, 0xff, 1}
	h := api{
		accounts: app, now: func() time.Time { return now }, protection: newProtection(cfg),
		directory: ldapAuthenticateFunc(func(_ context.Context, username, password string) ([]byte, error) {
			switch username {
			case "local", "operator":
				t.Fatalf("LDAP received credentials for a local account: %s", username)
			case "unavailable":
				return nil, errors.New("LDAP connection failed")
			case "listener", "renamed", "newcomer":
				if password == "sample" {
					return directoryID, nil
				}
			}
			return nil, ldapauth.ErrInvalidCredentials
		}),
	}.handler(nil)

	accountRequest(t, h, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200)
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("local"), nil, nil, 200)
	accountRequest(t, h, "POST", "/auth/login", map[string]string{"username": "local", "password": "sample"}, nil, nil, 401)
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 401)
	accountRequest(t, h, "POST", "/auth/login", credentialsFor("unavailable"), nil, nil, 503)
	signIn := func(name string, want int) string {
		t.Helper()
		result := accountRequest(t, h, "POST", "/auth/login", map[string]string{
			"username": name, "password": "sample",
		}, nil, nil, want)
		if want != 200 {
			return ""
		}
		session := accountRequest(t, h, "GET", "/auth/session", nil, cookieFrom(t, result), nil, 200)
		return decode[accounts.Profile](t, session).Username
	}
	if got := signIn("Listener", 200); got != "listener" {
		t.Fatalf("unexpected LDAP profile username %q", got)
	}
	accountRequest(t, localHandler, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 401)
	accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 409)
	if err := app.Store.ConfigureAdmin(t.Context(), "listener", testPassword); err == nil {
		t.Fatal("promoted an LDAP account to administrator")
	}
	if err := app.Store.SaveServerSettings(t.Context(), "operator", accounts.ServerSettings{}, now); err != nil {
		t.Fatal(err)
	}
	if got := signIn("renamed", 200); got != "listener" {
		t.Fatalf("renamed directory user lost their profile: got %q", got)
	}
	directoryID = []byte{2}
	signIn("newcomer", 403)
	if err := app.Store.SaveServerSettings(t.Context(), "operator", accounts.ServerSettings{RegistrationOpen: true}, now); err != nil {
		t.Fatal(err)
	}
	signIn("listener", 401)
	directoryID = []byte{0, 0x80, 0xff, 1}
	if _, err := app.Store.SetBan(t.Context(), "operator", "listener", true, now); err != nil {
		t.Fatal(err)
	}
	signIn("renamed", 401)
}

func TestLDAPOffboardingChecksBrowserAndReceiverCredentials(t *testing.T) {
	now := time.Now()
	app, local := accountHandler(t, &now)
	if err := app.Store.ConfigureAdmin(t.Context(), "operator", testPassword); err != nil {
		t.Fatal(err)
	}
	cfg := setupConfig(t)
	cfg.PublicOrigin = testOrigin
	id := []byte{0, 0x80, 0x2a, 0xff}
	var directoryErr error
	handler := api{
		accounts: app, now: func() time.Time { return now }, protection: newProtection(cfg),
		directory: ldapAccessFixture{
			ldapAuthenticateFunc: func(context.Context, string, string) ([]byte, error) { return id, nil },
			check: func(got []byte) error {
				if !bytes.Equal(id, got) {
					t.Fatalf("checked LDAP ID %v, want %v", got, id)
				}
				return directoryErr
			},
		},
	}.handler(nil)

	admin := cookieFrom(t, accountRequest(t, local, "POST", "/auth/login", credentialsFor("operator"), nil, nil, 200))
	member := cookieFrom(t, accountRequest(t, handler, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 200))
	key := issueListenBrainzToken(t, handler, member)
	validKey := func(want bool) {
		t.Helper()
		response := listenBrainzRequest(t, handler, "GET", "/1/validate-token", key, nil, 200)
		if got := decode[struct{ Valid bool }](t, response).Valid; got != want {
			t.Fatalf("receiver key validity = %v, want %v", got, want)
		}
	}
	settings := map[string]bool{"registration_open": true, "background_paused": false}
	saveSettings := func(want bool) {
		t.Helper()
		response := accountRequest(t, handler, "PUT", "/admin/settings", settings, admin, nil, 200)
		got := decode[accounts.ServerSettings](t, response).LDAPAccessChecks
		if got == nil || *got != want {
			t.Fatalf("LDAP access checks should be %v: %s", want, response.Body)
		}
	}
	saveSettings(true) // Earlier clients can omit the new setting.
	accountRequest(t, handler, "PUT", "/admin/settings", settings, member, nil, 403)

	directoryErr = errors.New("LDAP connection unavailable")
	accountRequest(t, handler, "GET", "/auth/session", nil, member, nil, 503)
	listenBrainzRequest(t, handler, "GET", "/1/validate-token", key, nil, 503)
	accountRequest(t, handler, "GET", "/auth/session", nil, admin, nil, 200)
	directoryErr = nil
	accountRequest(t, handler, "GET", "/auth/session", nil, member, nil, 200)
	validKey(true)

	settings["ldap_access_checks"] = false
	saveSettings(false)
	directoryErr = ldapauth.ErrInvalidCredentials
	accountRequest(t, handler, "GET", "/auth/session", nil, member, nil, 200)
	validKey(true)

	settings["ldap_access_checks"] = true
	saveSettings(true)
	validKey(false)
	directoryErr = nil
	accountRequest(t, handler, "GET", "/auth/session", nil, member, nil, 401)
	validKey(false)

	member = cookieFrom(t, accountRequest(t, handler, "POST", "/auth/login", credentialsFor("listener"), nil, nil, 200))
	key = issueListenBrainzToken(t, handler, member)
	directoryErr = ldapauth.ErrInvalidCredentials
	accountRequest(t, handler, "GET", "/auth/session", nil, member, nil, 401)
	directoryErr = nil
	validKey(false)
}
