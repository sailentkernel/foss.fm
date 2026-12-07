package store

import (
	"context"
	"database/sql"
	"slices"
)

// Use the rollup only when every event is inside the requested coverage. Legacy
// archives may retain plays outside their visible coverage, and date bounds are
// exact even when the listener changes timezone.
func aggregateListens(ctx context.Context, tx *sql.Tx, bounds Bounds) (string, error) {
	var complete bool
	err := tx.QueryRowContext(ctx, `
		SELECT NOT EXISTS (SELECT 1 FROM listen_rollup_dirty)
			AND NOT EXISTS (SELECT 1 FROM listens WHERE played_at_epoch < ?)
			AND NOT EXISTS (SELECT 1 FROM listens WHERE played_at_epoch >= ?)`, bounds.Start, bounds.End).Scan(&complete)
	if err != nil {
		return "", err
	}
	if complete {
		return "listen_rollups", nil
	}
	return "listen_rollup_events", nil
}

func rebuildListenRollups(ctx context.Context, tx *sql.Tx) error {
	var dirty bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM listen_rollup_dirty)").Scan(&dirty); err != nil || !dirty {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		DELETE FROM listen_rollups;
		INSERT INTO listen_rollups SELECT * FROM listen_rollup_totals;
		DELETE FROM listen_rollup_dirty;`)
	return err
}

// A correction only changes the rollups for its old and new recording. The
// track index constrains the rebuild even when the account has a large history.
type rollupRecording struct {
	title, artists string
}

func refreshRecordingRollups(ctx context.Context, tx *sql.Tx, recordings ...rollupRecording) error {
	const condition = " WHERE title = ? AND artists_json = ?"
	for _, recording := range slices.Compact(recordings) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM listen_rollups"+condition, recording.title, recording.artists); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO listen_rollups SELECT * FROM listen_rollup_totals"+condition,
			recording.title, recording.artists); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM listen_rollup_dirty")
	return err
}
