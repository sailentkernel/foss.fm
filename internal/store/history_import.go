package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"
)

type ImportResult struct {
	Added      int `json:"added"`
	Duplicates int `json:"duplicates"`
}

// ImportHistory stores each file as a multiset. A retry adds only occurrences
// missing from the library, while repeated plays inside a file remain distinct.
func (s *Store) ImportHistory(ctx context.Context, id SourceIdentity, service string, files [][]ListenInput, now time.Time) (ImportResult, error) {
	var result ImportResult
	err := s.write(ctx, func(tx *sql.Tx) error {
		current, err := sourceIdentity(ctx, tx, "SELECT source_url, source_timezone FROM sync_checkpoint WHERE id = 1")
		if err != nil {
			return err
		}
		if current != nil && *current != id {
			return errors.New("cannot import into a different history source")
		}
		if service == "" {
			return errors.New("no import service was specified")
		}
		first, last := int64(math.MaxInt64), int64(math.MinInt64)
		for _, rows := range files {
			n, err := insertListenRows(ctx, tx, rows, service)
			if err != nil {
				return err
			}
			result.Added += n
			result.Duplicates += len(rows) - n
			for _, row := range rows {
				first = min(first, row.PlayedAtUnix)
				last = max(last, row.PlayedAtUnix)
			}
		}
		if result.Added == 0 {
			return nil
		}
		start := time.Unix(first, 0).UTC().Truncate(24 * time.Hour)
		end := time.Unix(last, 0).UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at, covered_from, covered_to, last_success_at, commit_revision)
			VALUES (1, ?1, ?2, ?3, ?3, ?4, ?5, 1)
			ON CONFLICT (id) DO UPDATE SET import_start_at = min(import_start_at, excluded.import_start_at),
				covered_from = min(covered_from, excluded.covered_from), covered_to = max(covered_to, excluded.covered_to),
				last_success_at = excluded.last_success_at, commit_revision = commit_revision + 1`,
			id.URL, id.Timezone, start.Unix(), end.Unix(), now.Unix())
		return err
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}
