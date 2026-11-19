package viewer

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/store"
)

var fileIdentity = store.SourceIdentity{URL: "viewer:imports", Timezone: "UTC"}

type HistorySelection struct {
	Settings
	ID        string
	Kind      string
	HasFiles  bool
	HasMaloja bool
}

func (v *Viewer) CurrentHistory() HistorySelection {
	active, release := v.Active()
	defer release()
	result := HistorySelection{HasFiles: v.hasFiles, HasMaloja: v.hasMaloja}
	if active == nil {
		result.Settings = v.environmentSettings()
		return result
	}
	result.Settings, result.ID, result.Kind = active.Settings, active.ID, "maloja"
	if active.Sync == nil {
		result.Kind = "files"
	}
	return result
}

func (v *Viewer) filesPath() string { return v.config.DatabasePath + ".imports.db" }

func (v *Viewer) savedFileHistory(ctx context.Context) (*store.Store, error) {
	if _, err := os.Stat(v.filesPath()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	db, err := store.Open(ctx, v.filesPath())
	if err != nil {
		return nil, err
	}
	id, err := db.SourceIdentity(ctx)
	if err != nil || id == nil || *id != fileIdentity {
		v.closeHistory(db)
		return nil, err
	}
	return db, nil
}

func (v *Viewer) activateFiles(db *store.Store) {
	v.active = &Source{
		ID: v.accountSourceID(fileIdentity), DB: db,
		Settings: Settings{Timezone: fileIdentity.Timezone, SyncIntervalSeconds: v.defaultInterval()},
		zone:     time.UTC, stopSync: func() {}, stopArtwork: func() {},
	}
}

func (v *Viewer) ImportHistory(ctx context.Context, service string, rows [][]store.ListenInput, now time.Time) (store.ImportResult, error) {
	if err := v.lockSource(ctx); err != nil {
		return store.ImportResult{}, err
	}
	defer v.mu.Unlock()
	var db *store.Store
	if v.active != nil && v.active.Sync == nil {
		db = v.active.DB
	} else {
		var err error
		db, err = store.Open(ctx, v.filesPath())
		if err != nil {
			return store.ImportResult{}, err
		}
		defer v.closeHistory(db)
	}
	result, err := db.ImportHistory(ctx, fileIdentity, service, rows, now)
	if err == nil && result.Added > 0 {
		v.hasFiles = true
	}
	return result, err
}

func (v *Viewer) selectHistory(ctx context.Context, kind string, prepareMaloja func() error) error {
	if err := v.lockSource(ctx); err != nil {
		return err
	}
	defer v.mu.Unlock()
	switch kind {
	case "files":
		if v.active != nil && v.active.Sync == nil {
			return nil
		}
		db, err := v.savedFileHistory(ctx)
		if err != nil {
			return err
		}
		if db == nil {
			return &InputError{"Import a listening history file first."}
		}
		if err := v.base.SelectFiles(ctx); err != nil {
			v.closeHistory(db)
			return err
		}
		v.stopActive()
		v.activateFiles(db)
		return nil
	case "maloja":
		if v.active != nil && v.active.Sync != nil {
			return nil
		}
		id, err := v.base.ActiveSource(ctx)
		if err != nil {
			return err
		}
		if id == nil {
			return &InputError{"Connect a Maloja server first."}
		}
		db, settings, err := v.loadMaloja(ctx, *id)
		if err != nil {
			return err
		}
		if err = prepareMaloja(); err == nil {
			err = v.base.SelectSource(ctx, *id)
		}
		if err == nil {
			v.stopActive()
			err = v.activate(db, settings)
		}
		if err != nil {
			v.closeHistory(db)
		}
		return err
	default:
		return &InputError{"Choose imported history or Maloja."}
	}
}
