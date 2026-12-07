package store

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/migrations"
)

func BenchmarkLargeHistory(b *testing.B) {
	ctx := b.Context()
	path := filepath.Join(b.TempDir(), "history.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		b.Fatal(err)
	}
	for _, name := range names[:8] {
		body, err := migrations.Files.ReadFile(name)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			b.Fatal(err)
		}
	}
	const start = 1609459200
	const plays = 300_000
	if _, err := db.ExecContext(ctx, `
		WITH RECURSIVE series(n) AS (VALUES(0) UNION ALL SELECT n+1 FROM series WHERE n+1 < ?),
		fixture AS (SELECT n, (n * 109 + (n/10000)*1297) % 10000 AS track FROM series)
		INSERT INTO listens (id, played_at_epoch, title, artists_json, album, duration_seconds)
		SELECT printf('%064x.1', n), ? + n * 527, printf('Track %05d', track),
			json_array(printf('Artist %04d', track/10)), printf('Album %04d', track/5), 200 FROM fixture`, plays, start); err != nil {
		b.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO listen_artists (listen_id, artist) SELECT id, artists_json->>0 FROM listens`); err != nil {
		b.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at, covered_from, covered_to, commit_revision)
		VALUES (1, 'viewer:local', 'UTC', ?1, ?1, ?2, 2);
		PRAGMA user_version = 8;`, start, start+plays*527); err != nil {
		b.Fatal(err)
	}
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}
	begin := time.Now()
	s, err := Open(ctx, path)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	b.Logf("opened the 300,000-play version 8 database in %s", time.Since(begin))
	lifetime := Bounds{start, start + plays*527}
	overview, err := s.ReadOverview(ctx, lifetime)
	if err != nil || overview.Totals.Plays != plays || overview.Totals.UniqueTracks != 10_000 {
		b.Fatalf("the upgrade did not preserve the benchmark fixture: %+v, %v", overview, err)
	}
	month := Bounds{lifetime.End - 30*86400, lifetime.End}
	days := make([]DayBounds, 30)
	for i := range days {
		from := month.Start + int64(i)*86400
		days[i] = DayBounds{time.Unix(from, 0).UTC().Format(time.DateOnly), []Bounds{{from, from + 86400}}}
	}
	cases := []struct {
		name string
		run  func() error
	}{
		{"overview", func() error { _, err := s.ReadOverview(ctx, lifetime); return err }},
		{"overview_year", func() error {
			_, err := s.ReadOverview(ctx, Bounds{lifetime.End - 365*86400, lifetime.End})
			return err
		}},
		{"rankings", func() error { _, err := s.ReadRankings(ctx, lifetime, 5); return err }},
		{"artists", func() error {
			_, err := s.BrowseArtists(ctx, CatalogQuery{Bounds: lifetime, Limit: 24, Covers: true})
			return err
		}},
		{"albums", func() error { _, err := s.BrowseAlbums(ctx, CatalogQuery{Bounds: lifetime, Limit: 24}); return err }},
		{"artwork_discovery", func() error {
			return s.QueueLibraryArtwork(ctx, time.Now().UnixNano(), time.Now().Unix())
		}},
		{"profile", func() error {
			_, err := s.ReadMusicProfile(ctx, ListenQuery{Bounds: &lifetime, Artist: "Artist 0999"}, 24, 0)
			return err
		}},
		{"history", func() error { _, err := s.ListListens(ctx, ListenQuery{Bounds: &lifetime, Limit: 20}); return err }},
		{"history_search", func() error {
			_, err := s.ListListens(ctx, ListenQuery{Bounds: &lifetime, Search: "track 09999", Limit: 20})
			return err
		}},
		{"history_artist_missing", func() error {
			_, err := s.ListListens(ctx, ListenQuery{Bounds: &lifetime, Artist: "Never played", Limit: 20})
			return err
		}},
		{"library_search", func() error {
			_, err := s.SearchLibrary(ctx, LibraryQuery{Kind: "tracks", Search: "track 09999", Limit: 24})
			return err
		}},
		{"calendar_counts", func() error { _, err := s.ReadActivity(ctx, days); return err }},
		{"calendar_details", func() error { _, err := s.ReadActivity(ctx, days, "album"); return err }},
		{"calendar_collection", func() error { _, err := s.ListCollection(ctx, ListenQuery{Bounds: &month}, true); return err }},
		{"velocity", func() error { _, err := s.ReadVelocity(ctx, days, nil); return err }},
		{"labs_artist_map", func() error { _, err := s.ReadArtistMap(ctx, lifetime, 24); return err }},
		{"day_breakdown", func() error {
			_, err := s.ReadBreakdown(ctx, days[0].Intervals[0], &days[0], nil)
			return err
		}},
		{"labs_collection", func() error {
			query := ListenQuery{Bounds: &lifetime}
			for {
				page, err := s.ListCollection(ctx, query, true)
				if err != nil || page.Next == nil {
					return err
				}
				query.Before = page.Next
			}
		}},
	}
	for _, test := range cases {
		b.Run(test.name, func(b *testing.B) {
			for b.Loop() {
				if err := test.run(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
