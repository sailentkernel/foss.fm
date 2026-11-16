package syncer

import (
	"testing"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/maloja"
)

func TestScheduledTurnsYieldAndUseCommittedCoverage(t *testing.T) {
	today := date(t, "2026-11-16")
	floor := today.AddDate(0, 0, -28).Unix()
	db := newDatabase(t, floor)
	worker := func() *Worker {
		w := New(db, sourceFunc(func(_, _ time.Time, _, _ int) (maloja.Page, error) {
			return maloja.Page{List: []maloja.Scrobble{}}, nil
		}), time.UTC, 5*time.Minute)
		w.now = func() time.Time { return today.Add(time.Hour) }
		return w
	}
	polled, older, err := worker().ScheduledTurn(t.Context(), true)
	if err != nil || !polled || !older {
		t.Fatalf("expected poll and remaining backfill, got %v %v %v", polled, older, err)
	}
	for index := 1; index <= 3; index++ {
		polled, older, err := worker().ScheduledTurn(t.Context(), false)
		if err != nil || polled || older != (index < 3) {
			t.Fatalf("backfill turn %d: %v %v %v", index, polled, older, err)
		}
		checkpoint, err := db.LoadSyncCheckpoint(t.Context())
		start := today.AddDate(0, 0, -7*(index+1)).Unix()
		if err != nil || checkpoint.Coverage.From == nil || *checkpoint.Coverage.From != start {
			t.Fatalf("backfill did not commit one window: %+v %v", checkpoint.Coverage, err)
		}
	}
}
