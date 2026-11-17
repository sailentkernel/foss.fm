package accounts

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const adminPassphrase = "synthetic administrator passphrase"

func TestAdminBootstrapPreservesExistingAccounts(t *testing.T) {
	ctx, now := t.Context(), time.Now()
	path := filepath.Join(t.TempDir(), "viewer.db")
	root := path + ".accounts"
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db, hashSlots: make(chan struct{}, 1)}
	salt := random(16)
	hash, err := s.hash(adminPassphrase, salt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO accounts (id, username, salt, password_hash) VALUES ('legacy', 'listener', ?, ?)", salt, hash); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.ConfigureAdmin(ctx, "listener", adminPassphrase); err == nil {
		t.Fatal("promoted a preexisting website user")
	}
	p, _, err := s.Login(ctx, "listener", adminPassphrase, "", now)
	if err != nil || p.IsAdmin || p.ID != "legacy" {
		t.Fatalf("legacy website account changed: %+v, %v", p, err)
	}

	if err := s.ConfigureAdmin(ctx, "operator", adminPassphrase); err != nil {
		t.Fatal(err)
	}
	p, old, err := s.Login(ctx, "operator", adminPassphrase, "", now)
	if err != nil || !p.IsAdmin {
		t.Fatalf("administrator was not provisioned: %+v, %v", p, err)
	}
	if err := s.ConfigureAdmin(ctx, "operator", adminPassphrase); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, old, now); err != nil {
		t.Fatalf("unchanged credentials revoked session: %v", err)
	}
	rotated := adminPassphrase + " rotated"
	if err := s.ConfigureAdmin(ctx, "operator", rotated); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, old, now); !errors.Is(err, ErrSession) {
		t.Fatalf("password rotation retained old session: %v", err)
	}
	if _, _, err := s.Login(ctx, "operator", adminPassphrase, "", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("old password after rotation: %v", err)
	}
	p, token, err := s.Login(ctx, "operator", rotated, "", now)
	if err != nil || !p.IsAdmin {
		t.Fatalf("rotated credentials cannot sign in: %+v, %v", p, err)
	}
	if err := s.ConfigureAdmin(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, token, now); !errors.Is(err, ErrSession) {
		t.Fatalf("removed admin credentials retained session: %v", err)
	}
	if _, _, err := s.Login(ctx, "operator", rotated, "", now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("removed admin credentials can sign in: %v", err)
	}
}

func TestPausedAndBannedAccountsCannotClaimNewJobs(t *testing.T) {
	ctx, now := t.Context(), time.Now()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, _, err := s.Register(ctx, "listener", adminPassphrase, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ScheduleSettings(ctx, p.ID, now); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		for _, artwork := range []bool{false, true} {
			job, err := s.Claim(ctx, now, artwork)
			if err != nil || job.AccountID != want {
				t.Fatalf("claim artwork=%t: job %+v, error %v, want account %q", artwork, job, err, want)
			}
		}
	}
	if err := s.SaveServerSettings(ctx, "operator", ServerSettings{RegistrationOpen: true, BackgroundPaused: true}, now); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := s.SaveServerSettings(ctx, "operator", ServerSettings{RegistrationOpen: true}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBan(ctx, "operator", p.Username, true, now); err != nil {
		t.Fatal(err)
	}
	check("")
	if _, err := s.SetBan(ctx, "operator", p.Username, false, now); err != nil {
		t.Fatal(err)
	}
	check(p.ID)
}
