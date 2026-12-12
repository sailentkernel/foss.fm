package viewer

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/artwork"
	"github.com/sailentkernel/navidrome-viewer/internal/config"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const maxOpenViewers = 32

type entry struct {
	viewer   *Viewer
	ready    chan struct{}
	err      error
	refs     int
	lastUsed time.Time
}

type Accounts struct {
	Store     *accounts.Store
	config    config.Config
	providers *artwork.Providers
	ctx       context.Context
	cancel    context.CancelFunc
	workers   sync.WaitGroup
	leases    sync.WaitGroup
	closing   bool
	mu        sync.Mutex
	cache     map[string]*entry
	wakeArt   chan struct{}
	artMu     sync.Mutex
	artCtx    context.Context
	cancelArt context.CancelFunc
}

func OpenAccounts(ctx context.Context, cfg config.Config, runWorkers bool) (*Accounts, error) {
	db, err := accounts.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	if runWorkers {
		if err := db.ConfigureAdmin(ctx, cfg.AdminUsername, cfg.AdminPassword); err != nil {
			db.Close()
			return nil, err
		}
	}
	cfg.AdminPassword = ""
	lifetime, cancel := context.WithCancel(ctx)
	a := &Accounts{Store: db, config: cfg,
		providers: artwork.NewProvidersWithCredentials(cfg.AudioDBKey, cfg.FanartKey, cfg.ListenBrainzToken), ctx: lifetime, cancel: cancel, cache: make(map[string]*entry),
		wakeArt: make(chan struct{}, 2)}
	a.artCtx, a.cancelArt = context.WithCancel(lifetime)
	if runWorkers {
		for range cap(a.wakeArt) {
			a.start(a.scheduleArtwork)
		}
		a.start(a.cleanup)
	}
	return a, nil
}

func (a *Accounts) start(run func()) {
	a.workers.Add(1)
	go func() {
		defer a.workers.Done()
		run()
	}()
}

func (a *Accounts) ArtistGenres(ctx context.Context, name string) ([]string, error) {
	return a.providers.ArtistGenres(ctx, name)
}

func (a *Accounts) Close() {
	a.mu.Lock()
	a.closing = true
	a.mu.Unlock()
	a.cancel()
	a.workers.Wait()
	a.leases.Wait()
	for _, item := range a.cache {
		item.viewer.Close()
	}
	a.Store.Close()
}

func (a *Accounts) Acquire(ctx context.Context, id string) (*Viewer, func(), error) {
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return nil, nil, errors.New("foss.fm is shutting down")
	}
	// A request or job authenticated before deletion must not reopen its history.
	if _, err := a.Store.Username(ctx, id); err != nil {
		a.mu.Unlock()
		return nil, nil, err
	}
	if item := a.cache[id]; item != nil {
		item.refs++
		a.leases.Add(1)
		a.mu.Unlock()
		release := func() { a.release(id, item) }
		select {
		case <-ctx.Done():
			release()
			return nil, nil, ctx.Err()
		case <-item.ready:
			if item.err != nil {
				release()
				return nil, nil, item.err
			}
			return item.viewer, release, nil
		}
	}
	var evicted *Viewer
	if len(a.cache) >= maxOpenViewers {
		var oldestID string
		var oldest *entry
		for key, item := range a.cache {
			if item.refs == 0 && (oldest == nil || item.lastUsed.Before(oldest.lastUsed)) {
				oldestID, oldest = key, item
			}
		}
		if oldest == nil {
			a.mu.Unlock()
			return nil, nil, errors.New("all account database slots are busy")
		}
		evicted = oldest.viewer
		delete(a.cache, oldestID)
	}
	item := &entry{refs: 1, ready: make(chan struct{})}
	a.cache[id] = item
	a.leases.Add(1)
	a.mu.Unlock()
	if evicted != nil {
		evicted.Close()
	}

	cfg := a.config
	cfg.DatabasePath = a.Store.HistoryPath(id)
	// The cache owns the database upgrade. A disconnected first request can
	// release its lease without leaving the next request to restart the upgrade.
	item.viewer, item.err = open(a.ctx, cfg, a.providers, id)
	close(item.ready)
	if item.err != nil {
		a.release(id, item)
		return nil, nil, item.err
	}
	if err := ctx.Err(); err != nil {
		a.release(id, item)
		return nil, nil, err
	}
	return item.viewer, func() { a.release(id, item) }, nil
}

func (a *Accounts) release(id string, item *entry) {
	defer a.leases.Done()
	a.mu.Lock()
	defer a.mu.Unlock()
	item.refs--
	item.lastUsed = time.Now()
	if item.refs == 0 && item.err != nil {
		delete(a.cache, id)
	}
}

func (a *Accounts) DeleteAccount(ctx context.Context, actor, name, selfID string, now time.Time) error {
	id, err := a.Store.DeleteAccount(ctx, actor, name, selfID, now)
	if err != nil {
		return err
	}
	a.removeDeletedHistory(ctx, id)
	return nil
}

func (a *Accounts) removeDeletedHistory(ctx context.Context, id string) {
	a.mu.Lock()
	item := a.cache[id]
	if item != nil && item.refs != 0 {
		a.mu.Unlock()
		return
	}
	delete(a.cache, id)
	if item != nil {
		item.viewer.Close()
	}
	a.mu.Unlock()
	if err := a.Store.RemoveDeletedHistory(ctx, id); err != nil && ctx.Err() == nil {
		slog.Error("could not remove deleted foss.fm history", "error", err)
	}
}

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

func (a *Accounts) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for a.ctx.Err() == nil {
		if err := a.Store.Clean(a.ctx, time.Now()); err != nil && a.ctx.Err() == nil {
			slog.Error("could not clean foss.fm account store")
		}
		ids, err := a.Store.PendingHistoryDeletions(a.ctx)
		if err != nil && a.ctx.Err() == nil {
			slog.Error("could not read pending foss.fm account deletions", "error", err)
		}
		for _, id := range ids {
			a.removeDeletedHistory(a.ctx, id)
		}
		select {
		case <-a.ctx.Done():
		case <-ticker.C:
		}
	}
}
