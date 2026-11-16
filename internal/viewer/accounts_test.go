package viewer

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/config"
)

func TestAccountViewerCacheBoundsLiveHistoryStores(t *testing.T) {
	a, err := OpenAccounts(t.Context(), config.Config{
		DatabasePath: filepath.Join(t.TempDir(), "viewer.db"), SyncInterval: 10 * time.Minute,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	id := func(index int) string { return fmt.Sprintf("%032x", index) }
	var releases []func()
	defer func() {
		for _, release := range releases {
			release()
		}
	}()
	for index := range maxOpenViewers {
		_, release, err := a.Acquire(t.Context(), id(index))
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}
	if _, release, err := a.Acquire(t.Context(), id(maxOpenViewers)); err == nil {
		release()
		t.Fatal("an active viewer was evicted")
	}
	releases[0]()
	releases = releases[1:]
	for index := maxOpenViewers; index < maxOpenViewers+32; index++ {
		_, release, err := a.Acquire(t.Context(), id(index))
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if len(a.cache) != maxOpenViewers {
		t.Fatalf("cached %d viewers, want %d", len(a.cache), maxOpenViewers)
	}
}
