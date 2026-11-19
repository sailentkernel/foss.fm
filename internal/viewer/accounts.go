package viewer

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/accounts"
	"github.com/sailentkernel/maloja-viewer/internal/artwork"
	"github.com/sailentkernel/maloja-viewer/internal/config"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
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
	Store             *accounts.Store
	config            config.Config
	transport         *http.Transport
	providers         *artwork.Providers
	ctx               context.Context
	cancel            context.CancelFunc
	workers           sync.WaitGroup
	leases            sync.WaitGroup
	closing           bool
	mu                sync.Mutex
	cache             map[string]*entry
	wakeSync, wakeArt chan struct{}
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
	a := &Accounts{Store: db, config: cfg, transport: maloja.RestrictedTransport(cfg.MalojaAllowedNetworks),
		providers: artwork.NewProviders(), ctx: lifetime, cancel: cancel, cache: make(map[string]*entry),
		wakeSync: make(chan struct{}, 4), wakeArt: make(chan struct{}, 2)}
	if runWorkers {
		for range cap(a.wakeSync) {
			a.start(func() { a.schedule(false) })
		}
		for range cap(a.wakeArt) {
			a.start(func() { a.schedule(true) })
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
	a.transport.CloseIdleConnections()
	a.Store.Close()
}

func (a *Accounts) Acquire(ctx context.Context, id string) (*Viewer, func(), error) {
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return nil, nil, errors.New("Viewer is shutting down")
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
	// The legacy installation's server and credentials cannot be inherited by
	// anyone who registers. Each new account starts with a blank connection.
	cfg.MalojaURL, cfg.ImportStartDate = nil, nil
	cfg.BasicUser, cfg.BasicPassword = "", ""
	cfg.SourceZone = time.UTC
	item.viewer, item.err = open(ctx, a.ctx, cfg, false, a.transport, a.providers, id)
	close(item.ready)
	if item.err != nil {
		a.release(id, item)
		return nil, nil, item.err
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

func (a *Accounts) SaveSettings(ctx context.Context, v *Viewer, id string, settings Settings, now time.Time) error {
	settings.StartDate = nil
	err := v.save(ctx, settings, func() error {
		return a.Store.ScheduleSettings(ctx, id, now)
	})
	if err == nil {
		a.Wake(false)
		a.Wake(true)
	}
	return err
}

func (a *Accounts) SelectHistory(ctx context.Context, v *Viewer, id, kind string, now time.Time) error {
	err := v.selectHistory(ctx, kind, func() error { return a.Store.ScheduleSettings(ctx, id, now) })
	if err == nil && kind == "maloja" {
		a.Wake(false)
		a.Wake(true)
	}
	return err
}

func (a *Accounts) Wake(artwork bool) {
	queue := a.wakeSync
	if artwork {
		queue = a.wakeArt
	}
	// A batch of ready accounts should be able to use all worker slots.
	for range cap(queue) {
		select {
		case queue <- struct{}{}:
		default:
			return
		}
	}
}

func (a *Accounts) schedule(art bool) {
	wake := a.wakeSync
	if art {
		wake = a.wakeArt
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for a.ctx.Err() == nil {
		job, err := a.Store.Claim(a.ctx, time.Now(), art)
		if err == nil && job.AccountID != "" {
			a.turn(job, art)
			continue
		}
		select {
		case <-a.ctx.Done():
		case <-wake:
		case <-ticker.C:
		}
	}
}

func (a *Accounts) turn(job accounts.Job, art bool) {
	ctx, cancel := context.WithTimeout(a.ctx, 35*time.Second)
	defer cancel()
	next, poll := time.Now().Add(time.Minute), time.Unix(job.PollAt, 0)
	var artAt *int64
	var retryUntil int64
	delayArtwork := func(delay time.Duration) {
		epoch := time.Now().Add(delay).Unix()
		artAt = &epoch
	}
	defer func() {
		// Release leases even if the turn exhausted its deadline or shutdown
		// cancelled the work. Committed history and pending windows survive.
		finishCtx, stop := context.WithTimeout(context.WithoutCancel(a.ctx), 5*time.Second)
		defer stop()
		var err error
		if art {
			err = a.Store.FinishArtwork(finishCtx, job, artAt)
		} else {
			err = a.Store.FinishSync(finishCtx, job, next, poll, retryUntil)
		}
		if err != nil {
			a.Store.Record(finishCtx, accounts.Event{Event: "background_error", Detail: "finalize_work"}, time.Now())
		}
	}()

	v, release, err := a.Acquire(ctx, job.AccountID)
	if err != nil {
		a.logBackgroundError(ctx, job, "open_history")
		delayArtwork(time.Minute)
		return
	}
	defer release()
	source, unpin := v.Active()
	defer unpin()
	if source == nil || source.Sync == nil {
		next = time.Now().Add(24 * time.Hour)
		return
	}
	if art {
		if source.Artwork == nil {
			return
		}
		delayArtwork(30 * time.Second)
		for range 3 {
			worked, err := source.Artwork.Step(ctx)
			if err != nil {
				a.logBackgroundError(ctx, job, "artwork")
				return
			}
			if !worked {
				return
			}
		}
		delayArtwork(2 * time.Second)
		return
	}
	if source.Artwork != nil {
		_ = a.Store.StartArtwork(ctx, job.AccountID, time.Now())
	}
	due := !time.Now().Before(poll)
	polled, older, err := source.Sync.ScheduledTurn(ctx, due)
	if err != nil {
		delay := time.Minute
		detail := "sync"
		var upstream *maloja.Error
		if errors.As(err, &upstream) {
			detail = "sync: " + upstream.Code
			delay = max(delay, upstream.RetryAfter)
			if upstream.Code == "upstream_auth" || upstream.Code == "upstream_contract" {
				delay = max(delay, time.Duration(source.Settings.SyncIntervalSeconds)*time.Second)
			}
		}
		a.logBackgroundError(ctx, job, detail)
		next = time.Now().Add(delay)
		poll, retryUntil = next, next.Unix()
		return
	}
	if polled {
		poll = time.Now().Add(time.Duration(source.Settings.SyncIntervalSeconds) * time.Second)
	}
	next = poll
	if older || !polled && due {
		next = minTime(poll, time.Now().Add(2*time.Second))
		if !polled && due {
			next = time.Now().Add(2 * time.Second)
		}
	}
}

func (a *Accounts) logBackgroundError(ctx context.Context, job accounts.Job, detail string) {
	if a.ctx.Err() != nil {
		return
	}
	logCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer stop()
	username, _ := a.Store.Username(logCtx, job.AccountID)
	a.Store.Record(logCtx, accounts.Event{Event: "background_error", Actor: username, Detail: detail}, time.Now())
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func (a *Accounts) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for a.ctx.Err() == nil {
		if err := a.Store.Clean(a.ctx, time.Now()); err != nil && a.ctx.Err() == nil {
			slog.Error("could not clean Viewer account store")
		}
		select {
		case <-a.ctx.Done():
		case <-ticker.C:
		}
	}
}
