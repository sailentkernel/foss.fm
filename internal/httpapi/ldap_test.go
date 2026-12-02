package httpapi

import (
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
