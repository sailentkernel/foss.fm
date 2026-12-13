package accounts

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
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
	p, priorSession, err := s.Login(ctx, "listener", adminPassphrase, "", now)
	if err != nil || p.IsAdmin || p.ID != "legacy" {
		t.Fatalf("legacy website account changed: %+v, %v", p, err)
	}
	if err := s.ConfigureAdmin(ctx, "listener", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, priorSession, now); !errors.Is(err, ErrSession) {
		t.Fatalf("promotion retained a previous session: %v", err)
	}
	p, _, err = s.Login(ctx, "listener", adminPassphrase, "", now)
	if err != nil || !p.IsAdmin || p.ID != "legacy" {
		t.Fatalf("promotion did not preserve the website account: %+v, %v", p, err)
	}

	if err := s.ConfigureAdmin(ctx, "operator", "1234567"); err == nil {
		t.Fatal("provisioned an administrator with a seven-character password")
	}
	const shortPassword = "sample82"
	if err := s.ConfigureAdmin(ctx, "operator", shortPassword); err != nil {
		t.Fatal(err)
	}
	p, old, err := s.Login(ctx, "operator", shortPassword, "", now)
	if err != nil || !p.IsAdmin {
		t.Fatalf("administrator was not provisioned: %+v, %v", p, err)
	}
	if err := s.ConfigureAdmin(ctx, "operator", shortPassword); err != nil {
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
	if _, _, err := s.Login(ctx, "operator", shortPassword, "", now); !errors.Is(err, ErrInvalid) {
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
	if _, err := s.NudgeArtwork(ctx, p.ID, now.Unix(), now.Unix()); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		job, err := s.ClaimArtwork(ctx, now)
		if err != nil || job.AccountID != want {
			t.Fatalf("claim artwork: job %+v, error %v, want account %q", job, err, want)
		}
	}
	if err := s.SaveServerSettings(ctx, "operator", ServerSettings{RegistrationOpen: true, BackgroundPaused: true, OnlineArtwork: true}, now); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := s.SaveServerSettings(ctx, "operator", ServerSettings{RegistrationOpen: true}, now); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := s.SaveServerSettings(ctx, "operator", ServerSettings{RegistrationOpen: true, OnlineArtwork: true}, now); err != nil {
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
	now = now.Add(time.Minute)
	status, err := s.StartArtworkBackfill(ctx, now.Unix())
	if err != nil || status.LibrariesToScan != 1 {
		t.Fatalf("could not schedule bulk discovery: %+v, %v", status, err)
	}
	job, err := s.ClaimArtwork(ctx, now)
	if err != nil || job.AccountID != p.ID || !job.Scan {
		t.Fatalf("bulk discovery did not use the artwork worker: %+v, %v", job, err)
	}
	progress := store.ArtworkProgress{Total: 7, Ready: 4, Missing: 2, Retrying: 1}
	if err := s.SaveArtworkProgress(ctx, job, &progress, true, ""); err != nil {
		t.Fatal(err)
	}
	waitUntil := now.Add(2 * time.Minute).Unix()
	if err := s.FinishArtwork(ctx, job, &waitUntil); err != nil {
		t.Fatal(err)
	}
	status, err = s.ArtworkBackfill(ctx, now.Unix())
	if err != nil || status.LibrariesToScan != 0 || status.DueLibraries != 0 || status.ScanID != job.ScanID || status.ArtworkProgress != progress {
		t.Fatalf("scan did not finish: %+v, %v", status, err)
	}
	check("")
	// A deletion needs an early progress refresh, even during provider backoff.
	if err := s.RefreshArtworkAfterEdit(ctx, p.ID, now.Unix()); err != nil {
		t.Fatal(err)
	}
	refresh, err := s.ClaimArtwork(ctx, now)
	if err != nil || refresh.AccountID != p.ID || refresh.Scan || refresh.ScanID != job.ScanID {
		t.Fatalf("expected a snapshot refresh without new discovery: %+v, %v", refresh, err)
	}
	if err := s.FinishArtwork(ctx, refresh, &waitUntil); err != nil {
		t.Fatal(err)
	}
	stopped, err := s.PauseArtwork(ctx, now.Unix())
	if err != nil || !stopped.Paused || stopped.ArtworkProgress != progress {
		t.Fatalf("pause lost scan progress: %+v, %v", stopped, err)
	}
	now = time.Unix(waitUntil+1, 0)
	check("")
	resumed, err := s.StartArtworkBackfill(ctx, now.Unix())
	if err != nil || resumed.Paused || resumed.ScanID != job.ScanID || resumed.ArtworkProgress != progress {
		t.Fatalf("resume did not preserve the original scan: %+v, %v", resumed, err)
	}
	job, err = s.ClaimArtwork(ctx, now)
	if err != nil || job.AccountID != p.ID {
		t.Fatalf("resumed retry wasn't claimed: %+v, %v", job, err)
	}
	waitUntil = now.Add(time.Minute).Unix()
	if err := s.FinishArtwork(ctx, job, &waitUntil); err != nil {
		t.Fatal(err)
	}

	// Deferred retries survive a resume but don't prevent a separate discovery pass.
	next, err := s.StartArtworkBackfill(ctx, now.Unix())
	if err != nil || next.ScanID <= job.ScanID || next.LibrariesToScan != 1 {
		t.Fatalf("retry blocked new discovery: %+v, %v", next, err)
	}
	again, err := s.StartArtworkBackfill(ctx, now.Unix())
	if err != nil || again.ScanID != next.ScanID {
		t.Fatalf("duplicate discovery while scanning: %+v, %v", again, err)
	}
}
