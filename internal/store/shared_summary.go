package store

import (
	"context"
	"database/sql"
)

type SharedSections uint8

const (
	SharedTotals SharedSections = 1 << iota
	SharedArtists
	SharedAlbums
	SharedTracks
)

type sharedSummary struct {
	revision int64
	sections SharedSections
	Rankings
	Totals
}

// ReadSharedSummary reuses computed lifetime sections until a history commit.
func (s *Store) ReadSharedSummary(ctx context.Context, requested SharedSections) (summary sharedSummary, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		var revision int64
		var coverage Coverage
		if err := tx.QueryRowContext(ctx, `
			SELECT commit_revision, covered_from, covered_to FROM sync_checkpoint WHERE id = 1
		`).Scan(&revision, &coverage.From, &coverage.To); err != nil {
			return err
		}
		s.sharedMu.Lock()
		if s.shared.revision == revision {
			summary = s.shared
		}
		s.sharedMu.Unlock()
		summary.revision = revision

		bounds, _ := coverage.restrict(nil)
		for _, section := range []SharedSections{SharedTotals, SharedArtists, SharedAlbums, SharedTracks} {
			if requested&section == 0 || summary.sections&section != 0 {
				continue
			}
			var err error
			switch section {
			case SharedTotals:
				summary.Totals, err = totals(ctx, tx, bounds)
			case SharedArtists:
				summary.Artists, err = rankedArtists(ctx, tx, bounds, 5)
			case SharedAlbums:
				summary.Albums, err = rankedAlbums(ctx, tx, bounds, 5)
			case SharedTracks:
				summary.Tracks, err = rankedTracks(ctx, tx, bounds, 5)
			}
			if err != nil {
				return err
			}
			summary.sections |= section
		}
		return nil
	})
	if err != nil {
		return
	}
	s.sharedMu.Lock()
	defer s.sharedMu.Unlock()
	if s.shared.revision < summary.revision {
		s.shared = summary
	} else if s.shared.revision == summary.revision && s.shared.sections != summary.sections {
		// Concurrent readers may have requested different sections.
		if summary.sections&SharedTotals != 0 {
			s.shared.Totals = summary.Totals
		}
		if summary.sections&SharedArtists != 0 {
			s.shared.Artists = summary.Artists
		}
		if summary.sections&SharedAlbums != 0 {
			s.shared.Albums = summary.Albums
		}
		if summary.sections&SharedTracks != 0 {
			s.shared.Tracks = summary.Tracks
		}
		s.shared.sections |= summary.sections
	}
	return
}
