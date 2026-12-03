package viewer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/sailentkernel/navidrome-viewer/internal/artwork"
	"github.com/sailentkernel/navidrome-viewer/internal/config"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type Source struct {
	ID       string
	DB       *store.Store
	Artwork  *artwork.Queue
	Settings store.LocalSettings
}

type Viewer struct {
	mu     sync.RWMutex
	source Source
}

var legacySourceFile = regexp.MustCompile(`^\.source-[a-f0-9]{64}\.db$`)

func open(ctx context.Context, cfg config.Config, providers *artwork.Providers, accountID string) (*Viewer, error) {
	dir := filepath.Dir(cfg.DatabasePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	v := &Viewer{source: Source{ID: fmt.Sprintf("%x", sha256.Sum256([]byte("viewer:local\x00"+accountID))), DB: db,
		Artwork: artwork.NewQueue(db, providers)}}
	if err := v.initialize(ctx, cfg, dir); err != nil {
		v.Close()
		return nil, err
	}
	return v, nil
}

func (v *Viewer) initialize(ctx context.Context, cfg config.Config, dir string) error {
	db := v.source.DB
	if _, err := db.LocalSettings(ctx); err == sql.ErrNoRows {
		legacy, err := legacySettings(ctx, db, cfg.DatabasePath)
		if err != nil {
			return err
		}
		if err := db.InitializeLocalHistory(ctx, legacy); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	prefix := filepath.Base(cfg.DatabasePath)
	for _, entry := range entries {
		filename := entry.Name()
		suffix, samePrefix := strings.CutPrefix(filename, prefix)
		if !samePrefix || (suffix != ".imports.db" && !legacySourceFile.MatchString(suffix)) {
			continue
		}
		if !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, filename)
		if err := db.MergeLegacyHistory(ctx, path, filename); err != nil {
			return fmt.Errorf("migrate local archive: %w", err)
		}
		if err := store.ScrubLegacyArchive(ctx, path); err != nil {
			return fmt.Errorf("remove legacy archive credentials: %w", err)
		}
	}
	local, err := db.LocalSettings(ctx)
	if err != nil {
		return err
	}
	v.source.Settings = local
	return nil
}

func legacySettings(ctx context.Context, db *store.Store, path string) (store.LocalSettings, error) {
	result := store.LocalSettings{Timezone: "UTC"}
	base, err := db.SourceIdentity(ctx)
	if err != nil {
		return result, err
	}
	active, err := db.ActiveSource(ctx)
	if err != nil {
		return result, err
	}
	if base != nil {
		result.Timezone = base.Timezone
	}
	if active != nil && (base == nil || *active != *base) {
		path := fmt.Sprintf("%s.source-%x.db", path, sha256.Sum256([]byte(active.URL+"\x00"+active.Timezone)))
		info, err := os.Lstat(path)
		if err == nil && info.Mode().IsRegular() {
			result.Timezone = active.Timezone
			result.OnlineArtwork, err = store.LegacyArchiveArtworkEnabled(ctx, path)
			return result, err
		}
		if err != nil && !os.IsNotExist(err) {
			return result, err
		}
	}
	result.OnlineArtwork, err = db.LegacyArtworkEnabled(ctx)
	return result, err
}

func (v *Viewer) Active() (*Source, func()) {
	v.mu.RLock()
	return &v.source, v.mu.RUnlock
}

func (v *Viewer) SaveTimezone(ctx context.Context, zone string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	settings := v.source.Settings
	settings.Timezone = zone
	if err := v.source.DB.SaveLocalSettings(ctx, settings); err != nil {
		return err
	}
	v.source.Settings = settings
	return nil
}

func (v *Viewer) CheckReady(ctx context.Context) error { return v.source.DB.CheckReady(ctx) }

func (v *Viewer) Close() { _ = v.source.DB.Close() }
