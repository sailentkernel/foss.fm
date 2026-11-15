//go:build go1.25

package syncer

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/config"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

type schedulerDB struct {
	checkpoint store.Checkpoint
	latestPlay int64
}

func (d *schedulerDB) LoadSyncCheckpoint(context.Context) (store.Checkpoint, error) {
	return d.checkpoint, nil
}
func (*schedulerDB) BeginSyncAttempt(context.Context, int64) error         { return nil }
func (*schedulerDB) SavePendingWindow(context.Context, store.Window) error { return nil }
func (*schedulerDB) RecordSyncFailure(context.Context, string) error       { return nil }
func (d *schedulerDB) CommitWindow(_ context.Context, w store.Window, rows []store.ListenInput, at int64) error {
	for _, row := range rows {
		d.latestPlay = max(d.latestPlay, row.PlayedAtUnix)
	}
	if d.checkpoint.Coverage.From == nil || w.Start < *d.checkpoint.Coverage.From {
		d.checkpoint.Coverage.From = &w.Start
	}
	if d.checkpoint.Coverage.To == nil || w.End > *d.checkpoint.Coverage.To {
		d.checkpoint.Coverage.To = &w.End
	}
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

func TestManualSyncRequestsFreshPollAfterRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		floor, _, err := ImportFloor(time.Now(), time.UTC, nil)
		if err != nil {
			t.Fatal(err)
		}
		db := &schedulerDB{checkpoint: store.Checkpoint{ImportStartAt: floor}}
		var fail atomic.Bool
		var newestPlay atomic.Int64
		source := sourceFunc(func(from, until time.Time, _, _ int) (maloja.Page, error) {
			if fail.Load() {
				return maloja.Page{}, &maloja.Error{Code: "upstream_unavailable"}
			}
			newest := newestPlay.Load()
			if newest >= from.Unix() && newest < until.AddDate(0, 0, 1).Unix() {
				return maloja.Page{List: []maloja.Scrobble{rawRow(newest, "New Signal", "Glass Harbor")}}, nil
			}
			return maloja.Page{List: []maloja.Scrobble{}}, nil
		})
		w := New(db, source, time.UTC, 10*time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go w.Run(ctx)
		synctest.Wait()

		fail.Store(true)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		_, problem, err := w.ReadStatus(ctx)
		if err != nil || problem.State != "error" {
			t.Fatalf("expected a failed scheduled sync: %+v, %v", problem, err)
		}
		time.Sleep(time.Second)
		newest := time.Now().Unix()
		newestPlay.Store(newest)
		fail.Store(false)
		if !w.RequestSync() {
			t.Fatal("manual sync did not wake the retry")
		}
		synctest.Wait()
		checkpoint, result, err := w.ReadStatus(ctx)
		if err != nil || result.State != "idle" || result.ManualQueued || db.latestPlay != newest ||
			checkpoint.Coverage.To == nil || *checkpoint.Coverage.To != newest+1 {
			t.Fatalf("manual sync stopped at the old retry cutoff: %+v, %+v, newest %d, %v", checkpoint, result, db.latestPlay, err)
		}
	})
}

func TestManualSyncQueuesAheadOfMoreBackfill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		day := time.Now().Truncate(24 * time.Hour)
		floor, first := day.AddDate(0, 0, -30), day.AddDate(0, 0, -7)
		db := &schedulerDB{checkpoint: store.Checkpoint{ImportStartAt: floor.Unix()}}
		block := make(chan struct{})
		var sawBackfill, sawRefresh bool
		var newest int64
		source := sourceFunc(func(from, until time.Time, _, _ int) (maloja.Page, error) {
			if until.Before(first) && !sawBackfill {
				sawBackfill = true
				<-block
			}
			if newest >= from.Unix() && newest < until.AddDate(0, 0, 1).Unix() {
				sawRefresh = true
				return maloja.Page{List: []maloja.Scrobble{rawRow(newest, "New Signal", "Glass Harbor")}}, nil
			}
			return maloja.Page{List: []maloja.Scrobble{}}, nil
		})
		w := New(db, source, time.UTC, 10*time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go w.Run(ctx)
		synctest.Wait()
		if !sawBackfill || !w.RequestSync() || w.RequestSync() {
			close(block)
			t.Fatal("expected exactly one manual forward poll to queue during backfill")
		}
		time.Sleep(time.Second)
		newest = time.Now().Unix()
		close(block)
		synctest.Wait()
		if !sawRefresh || db.latestPlay != newest {
			t.Fatal("backfill did not yield to the requested forward poll")
		}
	})
}
