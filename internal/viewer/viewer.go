package viewer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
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
	URL                 string              `json:"source_url"`
	Timezone            string              `json:"source_timezone"`
	StartDate           *string             `json:"import_start_date"`
	OnlineArt           bool                `json:"online_artwork"`
	SyncIntervalSeconds int                 `json:"sync_interval_seconds"`
	HasBasicAuth        bool                `json:"has_basic_auth"`
	BasicAuth           *maloja.Credentials `json:"-"`
}

var ErrSourceBusy = errors.New("Maloja source is busy")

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
	transport http.RoundTripper
	namespace string

	mu        sync.RWMutex
	active    *Source
	hasFiles  bool
	hasMaloja bool
}

func Open(ctx context.Context, cfg config.Config, runWorkers bool) (*Viewer, error) {
	return open(ctx, ctx, cfg, runWorkers, nil, nil, "")
}

func open(ctx, lifetime context.Context, cfg config.Config, runWorkers bool, transport http.RoundTripper, providers *artwork.Providers, namespace string) (*Viewer, error) {
	if providers == nil {
		providers = artwork.NewProviders()
	}
	if err := os.MkdirAll(filepath.Dir(cfg.DatabasePath), 0700); err != nil {
		return nil, err
	}
	base, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	v := &Viewer{ctx: lifetime, config: cfg, base: base, providers: providers, run: runWorkers, transport: transport, namespace: namespace}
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
	v.hasMaloja = id != nil
	selected, err := v.base.FilesSelected(ctx)
	if err != nil {
		return err
	}
	files, err := v.savedFileHistory(ctx)
	if err != nil {
		return err
	}
	v.hasFiles = files != nil
	if selected && files != nil {
		v.activateFiles(files)
		return nil
	}
	if files != nil {
		v.closeHistory(files)
	}
	if id == nil {
		return v.bootstrap(ctx)
	}
	db, settings, err := v.loadMaloja(ctx, *id)
	if err != nil {
		return err
	}
	if err = v.activate(db, settings); err != nil {
		v.closeHistory(db)
	}
	return err
}

func (v *Viewer) loadMaloja(ctx context.Context, id store.SourceIdentity) (*store.Store, Settings, error) {
	db, err := v.historyDB(ctx, id)
	if err != nil {
		return nil, Settings{}, err
	}
	saved, err := db.LoadSourceSettings(ctx)
	if err == nil && saved == nil {
		err = errors.New("the selected source's history database is missing its settings")
	}
	var settings Settings
	if err == nil {
		settings = v.savedSettings(id, saved)
		if v.namespace != "" && settings.StartDate != nil {
			// Retire the former date preference without changing the committed coverage.
			settings.StartDate = nil
			checkpoint, loadErr := db.LoadSyncCheckpoint(ctx)
			err = loadErr
			if err == nil {
				err = db.SaveSource(ctx, id, settings.storeSettings(), checkpoint.ImportStartAt)
			}
		}
	}
	if err != nil {
		v.closeHistory(db)
		return nil, Settings{}, err
	}
	return db, settings, nil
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
	settings := Settings{URL: old.URL, Timezone: old.Timezone, SyncIntervalSeconds: v.defaultInterval()}
	if saved != nil {
		settings = v.savedSettings(*old, saved)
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
	value := Settings{Timezone: v.config.SourceZone.String(), SyncIntervalSeconds: v.defaultInterval()}
	if v.config.MalojaURL != nil {
		value.URL = v.config.MalojaURL.String()
	}
	if v.config.ImportStartDate != nil {
		date := v.config.ImportStartDate.Format(calendar.DateLayout)
		value.StartDate = &date
	}
	return value
}

func (v *Viewer) defaultInterval() int {
	seconds := int(v.config.SyncInterval.Seconds())
	if v.transport != nil {
		return min(max(seconds, 60), 86400)
	}
	return seconds
}

func (v *Viewer) savedSettings(id store.SourceIdentity, saved *store.SourceSettings) Settings {
	settings := Settings{URL: id.URL, Timezone: id.Timezone, StartDate: saved.ImportStartDate, OnlineArt: saved.OnlineArtwork,
		SyncIntervalSeconds: saved.SyncIntervalSeconds, HasBasicAuth: saved.BasicUser != ""}
	if settings.SyncIntervalSeconds == 0 {
		settings.SyncIntervalSeconds = v.defaultInterval()
	}
	if settings.HasBasicAuth {
		settings.BasicAuth = &maloja.Credentials{Username: saved.BasicUser, Password: saved.BasicPassword}
	}
	return settings
}

func (v *Viewer) validateMaloja(base *url.URL, auth *maloja.Credentials) error {
	if v.transport != nil {
		if addr, err := netip.ParseAddr(base.Hostname()); err == nil && !maloja.AllowedAddress(addr, v.config.MalojaAllowedNetworks) {
			return &InputError{"This network address is blocked by the server's network policy."}
		}
	}
	if auth != nil && ((auth.Username == "") != (auth.Password == "") ||
		(auth.Username != "" && (base.Scheme != "https" || strings.ContainsAny(auth.Username, ":\r\n") ||
			strings.ContainsAny(auth.Password, "\r\n") || len(auth.Username) > 256 || len(auth.Password) > 1024))) {
		return &InputError{"HTTP Basic authentication requires both fields and an HTTPS server URL."}
	}
	return nil
}

// Active pins the source and its database for a local read or short mutation.
// Call the returned release function even when a source is unconfigured.
func (v *Viewer) Active() (*Source, func()) {
	v.mu.RLock()
	return v.active, v.mu.RUnlock
}

func (v *Viewer) CurrentSettings() (Settings, string) {
	history := v.CurrentHistory()
	return history.Settings, history.ID
}

func (v *Viewer) CheckReady(ctx context.Context) error { return v.base.CheckReady(ctx) }

func (v *Viewer) TestConnection(ctx context.Context, raw string, auth *maloja.Credentials) (bool, error) {
	base, err := config.ParseURL(raw)
	if err != nil {
		return false, &InputError{err.Error()}
	}
	if auth == nil {
		current, _ := v.CurrentSettings()
		if current.URL == base.String() {
			auth = current.BasicAuth
		}
	}
	if err := v.validateMaloja(base, auth); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return syncer.TestConnection(ctx, v.malojaClient(base, auth))
}

func (v *Viewer) Save(ctx context.Context, settings Settings) error {
	return v.save(ctx, settings, nil)
}

func (v *Viewer) save(ctx context.Context, settings Settings, prepare func() error) error {
	base, err := config.ParseURL(settings.URL)
	if err != nil {
		return &InputError{err.Error()}
	}
	zone, err := calendar.LoadSourceZone(strings.TrimSpace(settings.Timezone))
	if err != nil {
		return &InputError{"Enter the source timezone as UTC, an IANA name such as Europe/Helsinki, or a fixed offset such as +02:00."}
	}
	settings.URL, settings.Timezone = base.String(), zone.String()
	defaultFloor, requested, err := importFloor(zone, settings.StartDate)
	if err != nil {
		return err
	}
	if settings.SyncIntervalSeconds != 0 && (settings.SyncIntervalSeconds < 60 || settings.SyncIntervalSeconds > 86400) {
		return &InputError{"Choose a sync interval between 1 minute and 24 hours."}
	}
	if err := v.validateMaloja(base, settings.BasicAuth); err != nil {
		return err
	}
	id := settings.identity()
	if err := v.lockSource(ctx); err != nil {
		return err
	}
	defer v.mu.Unlock()
	if prepare != nil {
		// Publish the durable wakeup before changing the history database. A
		// worker that claims it waits on this lock and observes the saved source.
		if err := prepare(); err != nil {
			return err
		}
	}
	if current := v.active; current != nil && current.Settings.identity() == id {
		if settings.BasicAuth == nil {
			settings.BasicAuth = current.Settings.BasicAuth
		}
		if settings.SyncIntervalSeconds == 0 {
			settings.SyncIntervalSeconds = current.Settings.SyncIntervalSeconds
		}
		settings.HasBasicAuth = settings.BasicAuth != nil && settings.BasicAuth.Username != ""
		return v.updateSource(ctx, current, settings, defaultFloor, requested)
	}
	db, err := v.historyDB(ctx, id)
	if err != nil {
		return err
	}
	if err := v.selectSource(ctx, db, &settings, defaultFloor, requested); err != nil {
		v.closeHistory(db)
		return err
	}
	v.stopActive()
	return v.activate(db, settings)
}

func (v *Viewer) lockSource(ctx context.Context) error {
	if v.transport == nil {
		v.mu.Lock()
		return nil
	}
	wait, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !v.mu.TryLock() {
		select {
		case <-ticker.C:
		case <-wait.Done():
			return ErrSourceBusy
		}
	}
	return nil
}

func (v *Viewer) updateSource(ctx context.Context, source *Source, settings Settings, def int64, requested *int64) error {
	dateChanged := !sameDate(source.Settings.StartDate, settings.StartDate)
	networkChanged := !sameAuth(source.Settings.BasicAuth, settings.BasicAuth)
	if dateChanged || networkChanged || settings.SyncIntervalSeconds != source.Settings.SyncIntervalSeconds {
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
	artChanged := settings.OnlineArt != source.Settings.OnlineArt || networkChanged
	source.Settings = settings
	if networkChanged {
		base, _ := config.ParseURL(settings.URL)
		source.client = v.malojaClient(base, settings.BasicAuth)
	}
	if artChanged {
		source.stopArtwork()
		v.startArtwork(source)
	}
	return nil
}

func (v *Viewer) selectSource(ctx context.Context, db *store.Store, settings *Settings, def int64, requested *int64) error {
	saved, err := db.LoadSourceSettings(ctx)
	if err != nil {
		return err
	}
	floor := chooseFloor(def, requested, store.Coverage{})
	if saved != nil {
		previous := v.savedSettings(settings.identity(), saved)
		if settings.BasicAuth == nil {
			settings.BasicAuth = previous.BasicAuth
		}
		if settings.SyncIntervalSeconds == 0 {
			settings.SyncIntervalSeconds = previous.SyncIntervalSeconds
		}
		checkpoint, err := db.LoadSyncCheckpoint(ctx)
		if err != nil {
			return err
		}
		floor = chooseFloor(def, requested, checkpoint.Coverage)
		if sameDate(saved.ImportStartDate, settings.StartDate) {
			floor = checkpoint.ImportStartAt
		}
	}
	if settings.SyncIntervalSeconds == 0 {
		settings.SyncIntervalSeconds = v.defaultInterval()
	}
	settings.HasBasicAuth = settings.BasicAuth != nil && settings.BasicAuth.Username != ""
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

func sameAuth(a, b *maloja.Credentials) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (s Settings) identity() store.SourceIdentity {
	return store.SourceIdentity{URL: s.URL, Timezone: s.Timezone}
}

func (s Settings) storeSettings() store.SourceSettings {
	saved := store.SourceSettings{ImportStartDate: s.StartDate, OnlineArtwork: s.OnlineArt, SyncIntervalSeconds: s.SyncIntervalSeconds}
	if s.BasicAuth != nil {
		saved.BasicUser, saved.BasicPassword = s.BasicAuth.Username, s.BasicAuth.Password
	}
	return saved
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
	source := &Source{ID: v.accountSourceID(settings.identity()), DB: db, Settings: settings, client: v.malojaClient(base, settings.BasicAuth), zone: zone}
	v.startSync(source)
	v.startArtwork(source)
	v.active = source
	v.hasMaloja = true
	return nil
}

func (v *Viewer) accountSourceID(identity store.SourceIdentity) string {
	id := sourceID(identity)
	if v.namespace != "" {
		hash := sha256.Sum256([]byte(v.namespace + "\x00" + id))
		id = hex.EncodeToString(hash[:])
	}
	return id
}

func (v *Viewer) malojaClient(base *url.URL, auth *maloja.Credentials) *maloja.Client {
	if auth != nil {
		return maloja.NewClientWithTransport(base, auth.Username, auth.Password, v.transport)
	}
	if v.config.MalojaURL != nil && base.String() == v.config.MalojaURL.String() {
		return maloja.NewClient(base, v.config.BasicUser, v.config.BasicPassword)
	}
	return maloja.NewClientWithTransport(base, "", "", v.transport)
}

func (v *Viewer) startSync(source *Source) {
	interval := time.Duration(source.Settings.SyncIntervalSeconds) * time.Second
	if interval == 0 {
		interval = v.config.SyncInterval
	}
	source.Sync = syncer.New(source.DB, source.client, source.zone, interval)
	source.Sync.ConfigureMetadata(source.DB, source.client, v.namespace != "" || source.Settings.StartDate == nil)
	source.stopSync = func() {}
	if v.run {
		source.stopSync = runWorker(v.ctx, source.Sync.Run)
	}
}

func (v *Viewer) startArtwork(source *Source) {
	source.Artwork = nil
	source.stopArtwork = func() {}
	if source.Settings.OnlineArt {
		source.Artwork = artwork.NewQueue(source.DB, source.client, v.providers)
		if v.run {
			source.stopArtwork = runWorker(v.ctx, source.Artwork.Run)
		}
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
