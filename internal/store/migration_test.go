package store

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/migrations"
)

func TestVersionNineHistoryUpgrades(t *testing.T) {
	for _, test := range []struct {
		name      string
		migration string
		tombstone bool
	}{
		{"main", "00009_deleted_listens.sql", true},
		{"optimize2", "00010_listen_rollups.sql", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "version-nine.sqlite")
			raw, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			names, err := fs.Glob(migrations.Files, "*.sql")
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range append(names[:8:8], test.migration) {
				body, err := migrations.Files.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := raw.ExecContext(ctx, string(body)); err != nil {
					t.Fatal(err)
				}
			}
			// The optimize2 schema already has the time index. Use the
			// historical credit shape in both fixtures, then fill its timestamp.
			if _, err := raw.ExecContext(ctx, `
				PRAGMA foreign_keys = ON;
				PRAGMA user_version = 9;
				INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at, covered_from, covered_to)
				VALUES (1, 'viewer:local', 'UTC', 0, 0, 86400);
				INSERT INTO listens (id, played_at_epoch, title, artists_json, duration_seconds)
				VALUES ('retained', 10, 'Retained track', '["Artist"]', 120),
				       ('other', 20, 'Other track', '["Artist"]', 60);
				INSERT INTO listen_artists (listen_id, artist) VALUES ('retained', 'Artist'), ('other', 'Artist');`); err != nil {
				t.Fatal(err)
			}
			if test.tombstone {
				if _, err := raw.ExecContext(ctx, "INSERT INTO deleted_listens VALUES ('other'); DELETE FROM listens WHERE id = 'other';"); err != nil {
					t.Fatal(err)
				}
			} else if _, err := raw.ExecContext(ctx, `
				UPDATE listen_artists SET artist_played_at = (SELECT played_at_epoch FROM listens WHERE id = listen_id);
			`); err != nil {
				t.Fatal(err)
			}
			if err := raw.Close(); err != nil {
				t.Fatal(err)
			}

			open := func(path string) *Store {
				t.Helper()
				db, err := Open(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				return db
			}
			check := func(db *Store) {
				t.Helper()
				want := int64(2)
				if test.tombstone {
					want = 1
				}
				overview, err := db.ReadOverview(ctx, Bounds{0, 86400})
				if err != nil || overview.Totals.Plays != want {
					t.Fatalf("history changed during upgrade: %+v, %v", overview, err)
				}
				page, err := db.ListListens(ctx, ListenQuery{Artist: "Artist", Limit: 20})
				if err != nil || int64(len(page.Items)) != want {
					t.Fatalf("artist index lost saved plays: %+v, %v", page, err)
				}
				var marked bool
				if err := db.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM deleted_listens WHERE id = 'other')").Scan(&marked); err != nil || marked != test.tombstone {
					t.Fatalf("deletion marker was not preserved: %v, %v", marked, err)
				}
			}

			destination := open(filepath.Join(t.TempDir(), "destination.sqlite"))
			if err := destination.InitializeLocalHistory(ctx, LocalSettings{Timezone: "UTC"}); err != nil {
				t.Fatal(err)
			}
			if test.tombstone {
				if _, err := destination.db.ExecContext(ctx, `
					INSERT INTO listens (id, played_at_epoch, title, artists_json)
					VALUES ('other', 20, 'Other track', '["Artist"]');
					INSERT INTO listen_artists (listen_id, artist, artist_played_at) VALUES ('other', 'Artist', 20);`); err != nil {
					t.Fatal(err)
				}
			}
			if err := destination.MergeLegacyHistory(ctx, path, "version-nine.sqlite"); err != nil {
				t.Fatal(err)
			}
			check(destination)

			upgrade := open(path)
			check(upgrade)
			var version int
			if err := upgrade.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 11 {
				t.Fatalf("unexpected upgraded schema: %d, %v", version, err)
			}
			corrected := ListenInput{PlayedAtUnix: 30, Title: "Corrected track", Artists: []string{"Corrected artist"}}
			if _, err := upgrade.UpdateListen(ctx, "retained", corrected, time.Unix(40, 0)); err != nil {
				t.Fatal(err)
			}
			assertRollups := func(want int) {
				t.Helper()
				var count int
				var dirty, priorPresent bool
				err := upgrade.db.QueryRowContext(ctx, `
					SELECT (SELECT count(*) FROM listen_rollups WHERE title = 'Corrected track'),
						EXISTS (SELECT 1 FROM listen_rollup_dirty),
						EXISTS (SELECT 1 FROM listen_rollups WHERE title = 'Retained track')
				`).Scan(&count, &dirty, &priorPresent)
				if err != nil || count != want || dirty || priorPresent {
					t.Fatalf("unexpected rollups after correction: count=%d dirty=%v prior=%v (%v)", count, dirty, priorPresent, err)
				}
			}
			assertRollups(1)
			if err := upgrade.DeleteListen(ctx, "retained", time.Unix(50, 0)); err != nil {
				t.Fatal(err)
			}
			assertRollups(0)
		})
	}
}
