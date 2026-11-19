package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type ImportResult struct {
	Added      int `json:"added"`
	Duplicates int `json:"duplicates"`
}

// ImportHistory stores each file as a multiset. A retry adds only occurrences
// missing from the library, while repeated plays inside a file remain distinct.
func (s *Store) ImportHistory(ctx context.Context, id SourceIdentity, service string, files [][]ListenInput, now time.Time) (ImportResult, error) {
	return s.importHistory(ctx, &id, service, files, now)
}

func (s *Store) ImportLocalHistory(ctx context.Context, service string, files [][]ListenInput, now time.Time) (ImportResult, error) {
	return s.importHistory(ctx, nil, service, files, now)
}

func (s *Store) importHistory(ctx context.Context, id *SourceIdentity, service string, files [][]ListenInput, now time.Time) (ImportResult, error) {
	if service == "" {
		return ImportResult{}, errors.New("no import service was specified")
	}
	var result ImportResult
	err := s.write(ctx, func(tx *sql.Tx) error {
		if id != nil {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at)
				VALUES (1, ?, ?, 0) ON CONFLICT (id) DO NOTHING`, id.URL, id.Timezone); err != nil {
				return err
			}
			current, err := sourceIdentity(ctx, tx, "SELECT source_url, source_timezone FROM sync_checkpoint WHERE id = 1")
			if err != nil {
				return err
			}
			if *current != *id {
				return errors.New("cannot import into a different history source")
			}
		}
		for _, rows := range files {
			added, err := insertListenRows(ctx, tx, rows, service)
			if err != nil {
				return err
			}
			result.Added += added
			result.Duplicates += len(rows) - added
		}
		if result.Added == 0 {
			return nil
		}
		return updateLocalCoverage(ctx, tx, now)
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}
