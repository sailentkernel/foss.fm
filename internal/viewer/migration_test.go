package viewer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/config"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
	"github.com/sailentkernel/navidrome-viewer/migrations"
)

func TestHistoryMigrationPreservesOldAndImportedListens(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.db")
	cfg := config.Config{DatabasePath: path}
	old := time.Date(2025, 7, 1, 21, 12, 0, 0, time.UTC).Unix()
	current := time.Date(2026, 11, 16, 11, 0, 0, 0, time.UTC)

	// Build the old database before the artwork and account migrations.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := migrations.Files.ReadFile("00001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	legacyID := fmt.Sprintf("%064x.1", 1)
	if _, err := raw.ExecContext(ctx, string(initial)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `
		INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at, covered_from, covered_to, last_error)
		VALUES (1, 'https://retired.synthetic', 'Europe/Helsinki', ?1, ?1, ?2, 'upstream_unavailable');
		INSERT INTO listens VALUES (?3, ?1, 'Legacy Track', '["Legacy Artist"]', 'Legacy Album', 125);
		INSERT INTO listen_artists VALUES (?3, 'Legacy Artist');
		PRAGMA user_version = 1;`, old, old+3600, legacyID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"00002_settings_and_artwork.sql", "00003_track_lengths_and_artwork_retry.sql", "00004_source_account_settings.sql"} {
		body, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx, string(body)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.ExecContext(ctx, `
		INSERT INTO source_settings (id, online_artwork, basic_username, basic_password)
		VALUES (1, 0, 'old-synthetic-user', 'synthetic-active-credential');
		PRAGMA user_version = 4;
	`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	archive := store.SourceIdentity{URL: "https://archive.synthetic", Timezone: "+02:00"}
	archivePath := fmt.Sprintf("%s.source-%x.db", path, sha256.Sum256([]byte(archive.URL+"\x00"+archive.Timezone)))
	seed := func(path string, id store.SourceIdentity, title string, timestamp int64) {
		t.Helper()
		db, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.ImportHistory(ctx, id, "lastfm", [][]store.ListenInput{{{
			PlayedAtUnix: timestamp, Title: title, Artists: []string{"Legacy Artist"},
		}}}, current); err != nil {
			t.Fatal(err)
		}
	}
	seed(path+".imports.db", store.SourceIdentity{URL: "viewer:imports", Timezone: "UTC"}, "Imported Track", old-86400)
	// Create the archive with the original schema and obsolete credentials.
	archiveDB, err := sql.Open("sqlite", archivePath)
	if err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names[:5] {
		body, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := archiveDB.ExecContext(ctx, string(body)); err != nil {
			t.Fatal(err)
		}
	}
	archivedAt := old + 86400
	if _, err := archiveDB.ExecContext(ctx, `
		INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at, covered_from, covered_to)
		VALUES (1, ?1, ?2, ?3, ?3, ?3 + 3600);
		INSERT INTO source_settings (id, online_artwork, basic_username, basic_password)
		VALUES (1, 0, 'old-synthetic-user', 'synthetic-archive-credential');
		INSERT INTO listens (id, played_at_epoch, title, artists_json)
		VALUES (?4, ?3, 'Archived Track', '["Legacy Artist"]');
		INSERT INTO listen_artists VALUES (?4, 'Legacy Artist');
		PRAGMA user_version = 5;`, archive.URL, archive.Timezone, archivedAt, fmt.Sprintf("%064x.1", 2)); err != nil {
		t.Fatal(err)
	}
	if err := archiveDB.Close(); err != nil {
		t.Fatal(err)
	}
	cleanArchive := path + ".imports.db"
	diskBefore, err := os.ReadFile(cleanArchive)
	if err != nil {
		t.Fatal(err)
	}

	openHistory := func() *Viewer {
		t.Helper()
		v, err := open(ctx, cfg, nil, "test-account")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(v.Close)
		return v
	}
	verify := func(ctx context.Context, v *Viewer, want int) string {
		t.Helper()
		source, release := v.Active()
		defer release()
		if source.Settings.Timezone != "Europe/Helsinki" {
			t.Fatalf("legacy timezone lost: %+v", source.Settings)
		}
		page, err := source.DB.ListListens(ctx, store.ListenQuery{Limit: 10})
		if err != nil || len(page.Items) != want {
			t.Fatalf("migration changed listening history: %+v, %v", page, err)
		}
		artistPage, err := source.DB.ListListens(ctx, store.ListenQuery{Artist: "Legacy Artist", Limit: 10})
		if err != nil || len(artistPage.Items) != 3 {
			t.Fatalf("legacy artist history is incomplete: %+v, %v", artistPage, err)
		}
		totals, err := source.DB.ReadOverview(ctx, store.Bounds{Start: old - 2*86400, End: current.Unix() + 86400})
		if err != nil || totals.Totals.Plays != int64(want) || totals.Totals.KnownDurationSeconds != 125 {
			t.Fatalf("migration changed the derived totals: %+v, %v", totals, err)
		}
		var found bool
		for _, row := range page.Items {
			found = found || row.ID == legacyID && row.DurationSeconds != nil && *row.DurationSeconds == 125
		}
		if !found {
			t.Fatal("legacy row ID or duration changed")
		}
		checkpoint, err := source.DB.LoadSyncCheckpoint(ctx)
		if err != nil || checkpoint.LastError != nil || checkpoint.Pending != nil {
			t.Fatalf("retired polling status leaked into dashboard: %+v, %v", checkpoint, err)
		}
		return source.ID
	}
	v := openHistory()
	id := verify(ctx, v, 3)
	source, release := v.Active()
	newListen := store.ListenBrainzListen{
		ListenInput:  store.ListenInput{PlayedAtUnix: current.Unix(), Title: "New Track", Artists: []string{"New Artist"}},
		RecordingKey: "synthetic recording", Metadata: json.RawMessage(`{"track_name":"New Track","artist_name":"New Artist"}`),
	}
	err = source.DB.SubmitListens(ctx, []store.ListenBrainzListen{newListen}, current)
	release()
	if err != nil {
		t.Fatal(err)
	}
	v.Close()
	if reopenedID := verify(ctx, openHistory(), 4); reopenedID != id {
		t.Fatal("history ID changed after restart")
	}
	diskAfter, err := os.ReadFile(cleanArchive)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(diskBefore) != sha256.Sum256(diskAfter) {
		t.Fatal("the archive without obsolete credential fields was changed")
	}
	for file, secret := range map[string]string{
		path: "synthetic-active-credential", archivePath: "synthetic-archive-credential",
	} {
		for _, suffix := range []string{"", "-wal"} {
			data, err := os.ReadFile(file + suffix)
			if suffix == "-wal" && os.IsNotExist(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(secret)) {
				t.Fatalf("retired credential remained in %s", filepath.Base(file+suffix))
			}
		}
	}
}
