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
