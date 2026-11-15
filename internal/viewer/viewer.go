package viewer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/artwork"
	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/config"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/syncer"
)

type Settings struct {
	URL       string  `json:"source_url"`
	Timezone  string  `json:"source_timezone"`
	StartDate *string `json:"import_start_date"`
	OnlineArt bool    `json:"online_artwork"`
}

type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

type Source struct {
	ID       string
	DB       *store.Store
	Sync     *syncer.Worker
	Artwork  *artwork.Queue
	Settings Settings

	client                *maloja.Client
	zone                  *time.Location
	stopSync, stopArtwork func()
}

// Viewer keeps the active source selector in the original database. Each
// different URL/timezone pair has its own history, checkpoint and artwork.
type Viewer struct {
	ctx       context.Context
	config    config.Config
	base      *store.Store
	providers *artwork.Providers
	run       bool

	mu     sync.RWMutex
	active *Source
}

func Open(ctx context.Context, cfg config.Config, runWorkers bool) (*Viewer, error) {
	if err := os.MkdirAll(filepath.Dir(cfg.DatabasePath), 0750); err != nil {
		return nil, err
	}
	base, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	v := &Viewer{ctx: ctx, config: cfg, base: base, providers: artwork.NewProviders(), run: runWorkers}
	if err := v.restore(ctx); err != nil {
		v.Close()
		return nil, err
	}
	return v, nil
}

func (v *Viewer) restore(ctx context.Context) error {
	id, err := v.base.ActiveSource(ctx)
	if err != nil {
		return err
	}
	if id == nil {
		return v.bootstrap(ctx)
	}
	db, err := v.historyDB(ctx, *id)
	if err != nil {
		return err
	}
	saved, err := db.LoadSourceSettings(ctx)
	if err == nil && saved == nil {
		err = errors.New("the selected source's history database is missing its settings")
	}
	if err == nil {
		err = v.activate(db, Settings{id.URL, id.Timezone, saved.ImportStartDate, saved.OnlineArtwork})
	}
	if err != nil {
		v.closeHistory(db)
	}
	return err
}

func (v *Viewer) bootstrap(ctx context.Context) error {
	env := v.environmentSettings()
	old, err := v.base.SourceIdentity(ctx)
	if err != nil {
		return err
	}
	if old == nil {
		if env.URL == "" {
			return nil
		}
		return v.Save(ctx, env)
	}
	saved, err := v.base.LoadSourceSettings(ctx)
	if err != nil {
		return err
	}
	settings := Settings{URL: old.URL, Timezone: old.Timezone}
	if saved != nil {
		settings.StartDate, settings.OnlineArt = saved.ImportStartDate, saved.OnlineArtwork
	} else {
		checkpoint, err := v.base.LoadSyncCheckpoint(ctx)
		if err != nil {
			return err
		}
		floor := checkpoint.ImportStartAt
		zone, err := calendar.LoadSourceZone(old.Timezone)
		if err != nil {
			return err
		}
		if env.URL == old.URL && env.Timezone == old.Timezone {
			settings.StartDate = env.StartDate
			def, requested, err := importFloor(zone, env.StartDate)
			if err != nil {
				return err
			}
			floor = min(floor, def)
			if requested != nil {
				floor = *requested
			}
		} else {
			// With no matching environment, the legacy checkpoint is the
			// only record of the operator's previous import floor.
			date := calendar.Date(time.Unix(floor, 0), zone).Format(calendar.DateLayout)
			settings.StartDate = &date
		}
		if err := v.base.SaveSource(ctx, *old, settings.storeSettings(), floor); err != nil {
			return err
		}
	}
	if err := v.base.SelectSource(ctx, *old); err != nil {
		return err
	}
	return v.activate(v.base, settings)
}

func (v *Viewer) environmentSettings() Settings {
	value := Settings{Timezone: v.config.SourceZone.String()}
	if v.config.MalojaURL != nil {
		value.URL = v.config.MalojaURL.String()
	}
	if v.config.ImportStartDate != nil {
		date := v.config.ImportStartDate.Format(calendar.DateLayout)
		value.StartDate = &date
	}
	return value
}

func (v *Viewer) Interval() time.Duration { return v.config.SyncInterval }

// Active pins the source and its database for a local read or short mutation.
// Call the returned release function even when a source is unconfigured.
func (v *Viewer) Active() (*Source, func()) {
	v.mu.RLock()
	return v.active, v.mu.RUnlock
}

func (v *Viewer) CurrentSettings() (Settings, string) {
	active, release := v.Active()
	defer release()
	if active == nil {
		return v.environmentSettings(), ""
	}
	return active.Settings, active.ID
}

func (v *Viewer) CheckReady(ctx context.Context) error { return v.base.CheckReady(ctx) }

func (v *Viewer) TestConnection(ctx context.Context, raw string) (bool, error) {
	base, err := config.ParseURL(raw)
	if err != nil {
		return false, &InputError{err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return syncer.TestConnection(ctx, v.malojaClient(base))
}

func (v *Viewer) Save(ctx context.Context, settings Settings) error {
	base, err := config.ParseURL(settings.URL)
	if err != nil {
		return &InputError{err.Error()}
	}
	zone, err := calendar.LoadSourceZone(strings.TrimSpace(settings.Timezone))
	if err != nil {
		return &InputError{"Enter the Maloja timezone as UTC, an IANA name such as Europe/Helsinki, or a fixed offset such as +02:00."}
	}
	settings.URL, settings.Timezone = base.String(), zone.String()
	defaultFloor, requested, err := importFloor(zone, settings.StartDate)
	if err != nil {
		return err
	}
	id := settings.identity()
	v.mu.Lock()
	defer v.mu.Unlock()
	if current := v.active; current != nil && current.Settings.identity() == id {
		return v.updateSource(ctx, current, settings, defaultFloor, requested)
	}
	db, err := v.historyDB(ctx, id)
	if err != nil {
		return err
	}
	if err := v.selectSource(ctx, db, settings, defaultFloor, requested); err != nil {
		v.closeHistory(db)
		return err
	}
	v.stopActive()
	return v.activate(db, settings)
}

func (v *Viewer) updateSource(ctx context.Context, source *Source, settings Settings, def int64, requested *int64) error {
	dateChanged := !sameDate(source.Settings.StartDate, settings.StartDate)
	if dateChanged {
		source.stopSync()
		defer v.startSync(source)
	}
	checkpoint, err := source.DB.LoadSyncCheckpoint(ctx)
	if err != nil {
		return err
	}
	floor := checkpoint.ImportStartAt
	if dateChanged {
		floor = chooseFloor(def, requested, checkpoint.Coverage)
	}
	if err := source.DB.SaveSource(ctx, settings.identity(), settings.storeSettings(), floor); err != nil {
		return err
	}
	artChanged := settings.OnlineArt != source.Settings.OnlineArt
	source.Settings = settings
	if artChanged {
		source.stopArtwork()
		v.startArtwork(source)
	}
	return nil
}

func (v *Viewer) selectSource(ctx context.Context, db *store.Store, settings Settings, def int64, requested *int64) error {
	saved, err := db.LoadSourceSettings(ctx)
	if err != nil {
		return err
	}
	floor := chooseFloor(def, requested, store.Coverage{})
	if saved != nil {
		checkpoint, err := db.LoadSyncCheckpoint(ctx)
		if err != nil {
			return err
		}
		floor = chooseFloor(def, requested, checkpoint.Coverage)
		if sameDate(saved.ImportStartDate, settings.StartDate) {
			floor = checkpoint.ImportStartAt
		}
	}
	if err := db.SaveSource(ctx, settings.identity(), settings.storeSettings(), floor); err != nil {
		return err
	}
	return v.base.SelectSource(ctx, settings.identity())
}

func chooseFloor(def int64, requested *int64, coverage store.Coverage) int64 {
	if requested != nil {
		return *requested
	}
	if coverage.From != nil {
		return min(def, *coverage.From)
	}
	return def
}

func importFloor(zone *time.Location, requested *string) (int64, *int64, error) {
	var date *time.Time
	if requested != nil {
		parsed, err := calendar.ParseDate(*requested)
		if err != nil {
			return 0, nil, &InputError{"Enter the oldest day to import as YYYY-MM-DD."}
		}
		date = &parsed
	}
	floor, explicit, err := syncer.ImportFloor(time.Now(), zone, date)
	if err != nil {
		return 0, nil, &InputError{err.Error()}
	}
	return floor, explicit, nil
}

func sameDate(a, b *string) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

func (s Settings) identity() store.SourceIdentity {
	return store.SourceIdentity{URL: s.URL, Timezone: s.Timezone}
}

func (s Settings) storeSettings() store.SourceSettings {
	return store.SourceSettings{ImportStartDate: s.StartDate, OnlineArtwork: s.OnlineArt}
}

func sourceID(id store.SourceIdentity) string {
	hash := sha256.Sum256([]byte(id.URL + "\x00" + id.Timezone))
	return hex.EncodeToString(hash[:])
}

func (v *Viewer) historyDB(ctx context.Context, id store.SourceIdentity) (*store.Store, error) {
	first, err := v.base.SourceIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if first == nil || *first == id {
		return v.base, nil
	}
	return store.Open(ctx, v.config.DatabasePath+".source-"+sourceID(id)+".db")
}

func (v *Viewer) activate(db *store.Store, settings Settings) error {
	// Saved source settings have already been validated. Check them again
	// before constructing a client when restoring an installation.
	base, err := config.ParseURL(settings.URL)
	if err != nil {
		return err
	}
	zone, err := calendar.LoadSourceZone(settings.Timezone)
	if err != nil {
		return err
	}
	source := &Source{ID: sourceID(settings.identity()), DB: db, Settings: settings, client: v.malojaClient(base), zone: zone}
	v.startSync(source)
	v.startArtwork(source)
	v.active = source
	return nil
}

func (v *Viewer) malojaClient(base *url.URL) *maloja.Client {
	if v.config.MalojaURL != nil && base.String() == v.config.MalojaURL.String() {
		return maloja.NewClient(base, v.config.BasicUser, v.config.BasicPassword)
	}
	return maloja.NewClient(base, "", "")
}

func (v *Viewer) startSync(source *Source) {
	source.Sync = syncer.New(source.DB, source.client, source.zone, v.Interval())
	source.Sync.ConfigureMetadata(source.DB, source.client, source.Settings.StartDate == nil)
	source.stopSync = func() {}
	if v.run {
		source.stopSync = runWorker(v.ctx, source.Sync.Run)
	}
}

func (v *Viewer) startArtwork(source *Source) {
	source.Artwork = nil
	source.stopArtwork = func() {}
	if source.Settings.OnlineArt && v.run {
		source.Artwork = artwork.NewQueue(source.DB, source.client, v.providers)
		source.stopArtwork = runWorker(v.ctx, source.Artwork.Run)
	}
}

func runWorker(parent context.Context, run func(context.Context)) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (v *Viewer) closeHistory(db *store.Store) {
	if db != v.base {
		db.Close()
	}
}

func (v *Viewer) stopActive() {
	if v.active != nil {
		v.active.stopSync()
		v.active.stopArtwork()
		v.closeHistory(v.active.DB)
		v.active = nil
	}
}

func (v *Viewer) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stopActive()
	v.base.Close()
}
