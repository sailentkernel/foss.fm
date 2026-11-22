package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

type ImportResult struct {
	Added      int `json:"added"`
	Duplicates int `json:"duplicates"`
}

// ImportHistory stores each file as a multiset against the account's existing
// listens, including those submitted by Navidrome or imported from other services.
func (s *Store) ImportHistory(ctx context.Context, id SourceIdentity, service string, files [][]ListenInput, now time.Time) (ImportResult, error) {
	return s.importHistory(ctx, &id, service, files, now)
}

type importEvent struct {
	at             int64
	title, artists string
}

func eventForImport(row ListenInput) importEvent {
	return importEvent{row.PlayedAtUnix, strings.ToLower(row.Title), importArtistKey(row.Artists)}
}

func importArtistKey(artists []string) string {
	names := make([]string, len(artists))
	for i, artist := range artists {
		names[i] = strings.ToLower(strings.TrimSpace(artist))
	}
	slices.Sort(names)
	return string(jsonTuple(slices.Compact(names)))
}

func (e importEvent) countSaved(ctx context.Context, query *sql.Stmt) (int, error) {
	rows, err := query.QueryContext(ctx, e.at, []byte(e.title))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var encoded string
		var artists []string
		if err := rows.Scan(&encoded); err != nil {
			return 0, err
		}
		if err := json.Unmarshal([]byte(encoded), &artists); err != nil {
			return 0, err
		}
		if importArtistKey(artists) == e.artists {
			count++
		}
	}
	return count, rows.Err()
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
