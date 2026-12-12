package viewer

import (
	"context"
	"log/slog"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (a *Accounts) WakeArtwork() {
	for range cap(a.wakeArt) {
		select {
		case a.wakeArt <- struct{}{}:
		default:
			return
		}
	}
}

func (a *Accounts) SaveServerSettings(ctx context.Context, actor string, settings accounts.ServerSettings, now time.Time) error {
	_, err := a.UpdateServerSettings(ctx, actor, settings.AsUpdate(), now)
	return err
}

func (a *Accounts) UpdateServerSettings(ctx context.Context, actor string, update accounts.ServerSettingsUpdate, now time.Time) (accounts.ServerSettings, error) {
	a.artMu.Lock()
	defer a.artMu.Unlock()
	settings, err := a.Store.UpdateServerSettings(ctx, actor, update, now)
	if err != nil {
		return accounts.ServerSettings{}, err
	}
	if !settings.OnlineArtwork {
		a.cancelArt()
	} else {
		if a.artCtx.Err() != nil {
			a.artCtx, a.cancelArt = context.WithCancel(a.ctx)
		}
		if !settings.BackgroundPaused {
			a.WakeArtwork()
		}
	}
	return settings, nil
}

func (a *Accounts) StartArtwork(ctx context.Context, now int64) (accounts.ArtworkBackfill, error) {
	a.artMu.Lock()
	defer a.artMu.Unlock()
	status, err := a.Store.StartArtworkBackfill(ctx, now)
	if err == nil {
		if a.artCtx.Err() != nil {
			a.artCtx, a.cancelArt = context.WithCancel(a.ctx)
		}
		a.WakeArtwork()
	}
	return status, err
}

func (a *Accounts) PauseArtwork(ctx context.Context, now int64) (accounts.ArtworkBackfill, error) {
	a.artMu.Lock()
	defer a.artMu.Unlock()
	status, err := a.Store.PauseArtwork(ctx, now)
	if err == nil {
		a.cancelArt()
	}
	return status, err
}

func (a *Accounts) scheduleArtwork() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for a.ctx.Err() == nil {
		a.artMu.Lock()
		run := a.artCtx
		job, err := a.Store.ClaimArtwork(a.ctx, time.Now())
		a.artMu.Unlock()
		if err == nil && job.AccountID != "" {
			a.artworkTurn(run, job)
			continue
		}
		select {
		case <-a.ctx.Done():
		case <-a.wakeArt:
		case <-ticker.C:
		}
	}
}

func (a *Accounts) artworkTurn(run context.Context, job accounts.Job) {
	ctx, cancel := context.WithTimeout(run, 45*time.Second)
	defer cancel()
	var next *int64
	var db *store.Store
	var release func()
	var scanned bool
	var issue string
	schedule := func(delay time.Duration) {
		at := time.Now().Add(delay).Unix()
		next = &at
	}
	report := func(reportCtx context.Context) error {
		if job.ScanID == 0 {
			return nil
		}
		var counts *store.ArtworkProgress
		reportIssue := issue
		if db != nil && (scanned || !job.Scan) {
			progress, err := db.ArtworkProgress(reportCtx, job.ScanID)
			if err != nil {
				reportIssue = store.StorageFailure(err)
			} else {
				counts = &progress
				if reportIssue == "" && progress.WaitingOn != "" {
					reportIssue = "provider " + progress.WaitingOn
				}
			}
		}
		return a.Store.SaveArtworkProgress(reportCtx, job, counts, scanned, reportIssue)
	}
	defer func() {
		if release != nil {
			defer release()
		}
		finishCtx, stop := context.WithTimeout(context.WithoutCancel(a.ctx), 5*time.Second)
		defer stop()
		if err := report(finishCtx); err != nil {
			a.logBackgroundError(finishCtx, job, "report_artwork_progress", err)
		}
		if run.Err() != nil && a.ctx.Err() == nil {
			schedule(0)
		}
		if err := a.Store.FinishArtwork(finishCtx, job, next); err != nil {
			a.logBackgroundError(finishCtx, job, "finalize_artwork", err)
		}
	}()
	fail := func(operation string, err error) {
		if ctx.Err() != nil {
			return
		}
		issue = store.StorageFailure(err)
		a.logBackgroundError(ctx, job, operation, err)
		if issue == "storage_limit" {
			schedule(30 * time.Minute)
		}
	}

	schedule(time.Minute)
	v, release, err := a.Acquire(ctx, job.AccountID)
	if err != nil {
		fail("open_history", err)
		return
	}
	source, unpin := v.Active()
	queue := source.Artwork
	db = source.DB
	unpin()
	schedule(30 * time.Second)
	if job.Scan {
		if err := db.QueueLibraryArtwork(ctx, job.ScanID, time.Now().Unix()); err != nil {
			fail("scan_artwork", err)
			return
		}
		scanned = true
		if err := report(ctx); err != nil {
			fail("report_artwork_progress", err)
			return
		}
	}
	for range 3 {
		settings, err := a.Store.Settings(ctx)
		if err != nil || !settings.OnlineArtwork || settings.BackgroundPaused || settings.ArtworkPaused {
			return
		}
		worked, err := queue.Step(ctx)
		if err != nil {
			fail("artwork", err)
			return
		}
		if !worked {
			break
		}
	}
	due, err := db.ArtworkDue(ctx)
	if err != nil {
		fail("schedule_artwork", err)
		return
	}
	next = due
}

func (a *Accounts) logBackgroundError(ctx context.Context, job accounts.Job, operation string, err error) {
	if a.ctx.Err() != nil {
		return
	}
	code := store.StorageFailure(err)
	slog.Warn("artwork background work failed", "operation", operation, "code", code, "error", err)
	logCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer stop()
	username, _ := a.Store.Username(logCtx, job.AccountID)
	a.Store.Record(logCtx, accounts.Event{Event: "background_error", Actor: username, Detail: operation + " " + code}, time.Now())
}
