package store

import (
	"context"
	"database/sql"
)

type TrackLength struct {
	Title   string
	Artists []string
	Seconds int64
}

func (s *Store) TrackLengthsPending(ctx context.Context) (bool, error) {
	var pending bool
	err := s.db.QueryRowContext(ctx, "SELECT track_lengths_pending FROM sync_checkpoint WHERE id = 1").Scan(&pending)
	return pending, err
}

// ImportTrackLengths enriches plays saved before track lengths were imported.
// Keep the original recorded duration and the stable listen ID unchanged.
func (s *Store) ImportTrackLengths(ctx context.Context, lengths []TrackLength) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			WITH lengths AS MATERIALIZED (
				SELECT value->>'Title' AS title, value->>'Artists' AS artists, min(value->>'Seconds') AS seconds
				FROM json_each(?) GROUP BY 1, 2 HAVING min(value->>'Seconds') = max(value->>'Seconds')
			)
			UPDATE listens SET track_length_seconds = lengths.seconds
			FROM lengths WHERE listens.title = lengths.title AND listens.artists_json = lengths.artists
				AND listens.duration_seconds IS NULL AND listens.track_length_seconds IS NULL`, string(jsonTuple(lengths)))
		if err != nil {
			return err
		}
		changed, err := res.RowsAffected()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE sync_checkpoint SET track_lengths_pending = 0,
			commit_revision = commit_revision + (? > 0) WHERE id = 1`, changed)
		return err
	})
}

// DiscoverImportFloor can replace the provisional floor before the first window.
// After scanning starts, it only extends history backward.
func (s *Store) DiscoverImportFloor(ctx context.Context, floor int64) error {
	return s.exec(ctx, `UPDATE sync_checkpoint SET import_start_at =
		CASE WHEN covered_from IS NULL AND pending_kind IS NULL THEN ?
		ELSE min(import_start_at, ?) END WHERE id = 1`, floor, floor)
}
