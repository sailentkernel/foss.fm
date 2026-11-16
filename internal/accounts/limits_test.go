package accounts

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimitIsAtomicAcrossStoreHandles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "viewer.db")
	open := func() *Store {
		t.Helper()
		db, err := Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	first, second := open(), open()
	now := time.Unix(1800, 0)
	rule := Limit{Key: "test", Window: time.Minute, Max: 10}
	var accepted atomic.Int64
	var jobs sync.WaitGroup
	for index := range 64 {
		db := first
		if index%2 == 0 {
			db = second
		}
		jobs.Add(1)
		go func() {
			defer jobs.Done()
			after, err := db.Take(t.Context(), now, rule)
			switch {
			case err != nil:
				t.Errorf("taking a rate limit: %v", err)
			case after == 0:
				accepted.Add(1)
			case after != time.Minute:
				t.Errorf("unexpected delay %s", after)
			}
		}()
	}
	jobs.Wait()
	if n := accepted.Load(); n != 10 {
		t.Fatalf("accepted %d requests, want 10", n)
	}
	if after, err := second.Take(t.Context(), now.Add(time.Minute), rule); err != nil || after != 0 {
		t.Fatalf("budget did not refresh at the next window: %s %v", after, err)
	}
}
