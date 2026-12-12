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
		a.ensureArtworkContextLocked()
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
		a.ensureArtworkContextLocked()
		a.WakeArtwork()
	}
	return status, err
}

func (a *Accounts) ensureArtworkContextLocked() {
	if a.artCtx.Err() != nil {
		a.artCtx, a.cancelArt = context.WithCancel(a.ctx)
	}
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

// One claim spans two databases. Keep the history open until its final
// progress snapshot has been recorded in the account scheduler.
type artworkTurn struct {
	job     accounts.Job
	history *store.Store
	scanned bool
	issue   string
	next    *int64
}

func (turn *artworkTurn) schedule(delay time.Duration) {
	at := time.Now().Add(delay).Unix()
	turn.next = &at
}

func (turn *artworkTurn) report(ctx context.Context, scheduler *accounts.Store) error {
	job := turn.job
	if job.ScanID == 0 {
		return nil
	}
	counts, issue := turn.snapshot(ctx)
	return scheduler.SaveArtworkProgress(ctx, job, counts, turn.scanned, issue)
}

func (turn *artworkTurn) snapshot(ctx context.Context) (*store.ArtworkProgress, string) {
	if turn.history == nil || turn.job.Scan && !turn.scanned {
		// Discovery has not finished. Leave any previous counts intact.
		return nil, turn.issue
	}
	progress, err := turn.history.ArtworkProgress(ctx, turn.job.ScanID)
	if err != nil {
		return nil, store.StorageFailure(err)
	}
	issue := turn.issue
	if issue == "" && progress.WaitingOn != "" {
		issue = "provider " + progress.WaitingOn
	}
	return &progress, issue
}

func (a *Accounts) finishArtwork(run context.Context, turn *artworkTurn) {
	// Pausing or shutting down cancels the work, but the lease still needs
	// to be released. Only an operator interruption calls for immediate retry.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 5*time.Second)
	defer cancel()
	if err := turn.report(ctx, a.Store); err != nil {
		a.logBackgroundError(ctx, turn.job, "report_artwork_progress", err)
	}
	if run.Err() != nil && a.ctx.Err() == nil {
		turn.schedule(0)
	}
	if err := a.Store.FinishArtwork(ctx, turn.job, turn.next); err != nil {
		a.logBackgroundError(ctx, turn.job, "finalize_artwork", err)
	}
}

func (a *Accounts) artworkTurn(run context.Context, job accounts.Job) {
	ctx, cancel := context.WithTimeout(run, 45*time.Second)
	defer cancel()
	turn := artworkTurn{job: job}
	fail := func(operation string, err error) {
		if ctx.Err() != nil {
			return
		}
		turn.issue = store.StorageFailure(err)
		a.logBackgroundError(ctx, job, operation, err)
		if turn.issue == "storage_limit" {
			turn.schedule(30 * time.Minute)
		}
	}

	turn.schedule(time.Minute)
	v, release, err := a.Acquire(ctx, job.AccountID)
	if release != nil {
		defer release()
	}
	defer a.finishArtwork(run, &turn)
	if err != nil {
		fail("open_history", err)
		return
	}
	source, unpin := v.Active()
	queue := source.Artwork
	turn.history = source.DB
	unpin()
	turn.schedule(30 * time.Second)
	if job.Scan {
		if err := turn.history.QueueLibraryArtwork(ctx, job.ScanID, time.Now().Unix()); err != nil {
			fail("scan_artwork", err)
			return
		}
		turn.scanned = true
		if err := turn.report(ctx, a.Store); err != nil {
			fail("report_artwork_progress", err)
			return
		}
	}
	for range 3 {
		settings, err := a.Store.Settings(ctx)
		if err != nil {
			if ctx.Err() == nil {
				a.logBackgroundError(ctx, job, "read_server_settings", err)
			}
			return
		}
		if !settings.OnlineArtwork || settings.BackgroundPaused || settings.ArtworkPaused {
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
	due, err := turn.history.ArtworkDue(ctx)
	if err != nil {
		fail("schedule_artwork", err)
		return
	}
	turn.next = due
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
