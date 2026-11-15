//go:build go1.25

package syncer

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/config"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

type schedulerDB struct{ checkpoint store.Checkpoint }

func (d *schedulerDB) LoadSyncCheckpoint(context.Context) (store.Checkpoint, error) {
	return d.checkpoint, nil
}
func (*schedulerDB) BeginSyncAttempt(context.Context, int64) error         { return nil }
func (*schedulerDB) SavePendingWindow(context.Context, store.Window) error { return nil }
func (*schedulerDB) RecordSyncFailure(context.Context, string) error       { return nil }
func (d *schedulerDB) CommitWindow(_ context.Context, w store.Window, _ []store.ListenInput, at int64) error {
	if d.checkpoint.Coverage.From == nil {
		d.checkpoint.Coverage.From = &w.Start
	}
	d.checkpoint.Coverage.To = &w.End
	d.checkpoint.LastSuccessAt = &at
	d.checkpoint.Revision++
	return nil
}

func TestDefaultScheduleRunsWithoutBrowser(t *testing.T) {
	for _, key := range []string{"SYNC_INTERVAL", "MALOJA_URL", "SYNC_START_DATE", "MALOJA_SOURCE_TIMEZONE", "MALOJA_BASIC_USER", "MALOJA_BASIC_PASSWORD"} {
		t.Setenv(key, "")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		floor, _, err := ImportFloor(time.Now(), time.UTC, nil)
		if err != nil {
			t.Fatal(err)
		}
		db := &schedulerDB{checkpoint: store.Checkpoint{ImportStartAt: floor}}
		worker := New(db, sourceFunc(func(_, _ time.Time, _, _ int) (maloja.Page, error) {
			return maloja.Page{List: []maloja.Scrobble{}}, nil
		}), time.UTC, cfg.SyncInterval)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		revision := func() int64 {
			checkpoint, _, err := worker.ReadStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return checkpoint.Revision
		}
		go worker.Run(ctx)
		synctest.Wait()
		initial := revision()
		if initial == 0 {
			t.Fatal("startup did not import")
		}
		time.Sleep(10*time.Minute - time.Second)
		synctest.Wait()
		if revision() != initial {
			t.Fatal("scheduler ran before ten minutes")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if revision() <= initial {
			t.Fatal("scheduler did not import after ten minutes")
		}
	})
}
