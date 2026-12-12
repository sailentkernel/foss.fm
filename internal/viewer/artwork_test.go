package viewer

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/config"
)

func TestArtworkTurnReleasesInterruptedAndFailedScans(t *testing.T) {
	ctx := t.Context()
	app, err := OpenAccounts(ctx, config.Config{DatabasePath: filepath.Join(t.TempDir(), "viewer.db")}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	now := time.Now()
	profile, _, err := app.Store.Register(ctx, "listener", "synthetic-password", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SaveServerSettings(ctx, "operator", accounts.ServerSettings{OnlineArtwork: true}, now); err != nil {
		t.Fatal(err)
	}
	scan, err := app.StartArtwork(ctx, now.Unix())
	if err != nil {
		t.Fatal(err)
	}
	claim := func(at time.Time) accounts.Job {
		t.Helper()
		job, err := app.Store.ClaimArtwork(ctx, at)
		if err != nil || job.AccountID != profile.ID || !job.Scan || job.ScanID != scan.ScanID {
			t.Fatalf("claiming the original scan: %+v, %v", job, err)
		}
		return job
	}

	// Stop after claiming a job but before opening the history.
	job := claim(now)
	run := app.artCtx
	if _, err := app.PauseArtwork(ctx, now.Unix()); err != nil {
		t.Fatal(err)
	}
	app.artworkTurn(run, job)
	if _, err := app.StartArtwork(ctx, now.Unix()); err != nil {
		t.Fatal(err)
	}
	job = claim(time.Now())

	// An inaccessible history must retain the discovery job and back off.
	path := app.Store.HistoryPath(profile.ID)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	app.artworkTurn(app.artCtx, job)
	status, err := app.Store.ArtworkBackfill(ctx, time.Now().Unix())
	if err != nil || status.FailedLibraries != 1 || status.LibrariesToScan != 1 || status.Issue != "store_unavailable" {
		t.Fatalf("failed discovery: %+v, %v", status, err)
	}
	if immediate, err := app.Store.ClaimArtwork(ctx, time.Now()); err != nil || immediate.AccountID != "" {
		t.Fatalf("job retried without backoff: %+v, %v", immediate, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Minute)
	app.artworkTurn(app.artCtx, claim(later))
	status, err = app.Store.ArtworkBackfill(ctx, later.Unix())
	if err != nil || status.ScanID != scan.ScanID || status.LibrariesToScan != 0 || status.FailedLibraries != 0 || status.Issue != "" {
		t.Fatalf("recovered discovery: %+v, %v", status, err)
	}
}
