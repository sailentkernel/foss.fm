package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
)

type Coverage struct {
	From, To *int64
}

func (c Coverage) Includes(start, end int64) bool {
	return c.From != nil && *c.From <= start && end <= *c.To
}

type Window struct {
	Kind        string
	From, Until time.Time
	Start, End  int64
}

type Checkpoint struct {
	ImportStartAt int64
	Coverage      Coverage
	Pending       *Window
	LastAttemptAt *int64
	LastSuccessAt *int64
	LastError     *string
}

func (s *Store) InitializeSource(ctx context.Context, sourceURL, zone string, defaultFloor int64, requestedFloor *int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var savedURL, savedZone string
	var savedFloor int64
	err = tx.QueryRowContext(ctx, "SELECT source_url, source_timezone, import_start_at FROM sync_checkpoint WHERE id = 1").
		Scan(&savedURL, &savedZone, &savedFloor)
	if errors.Is(err, sql.ErrNoRows) {
		floor := defaultFloor
		if requestedFloor != nil {
			floor = *requestedFloor
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at)
			VALUES (1, ?, ?, ?)`, sourceURL, zone, floor); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if savedURL != sourceURL || savedZone != zone {
		return errors.New("the configured Maloja URL or timezone differs from this database; use a separate database")
	}
	if requestedFloor != nil && *requestedFloor < savedFloor {
		if _, err := tx.ExecContext(ctx, "UPDATE sync_checkpoint SET import_start_at = ? WHERE id = 1", *requestedFloor); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readCoverage(ctx context.Context, db rowReader) (coverage Coverage, err error) {
	err = db.QueryRowContext(ctx, "SELECT covered_from, covered_to FROM sync_checkpoint WHERE id = 1").
		Scan(&coverage.From, &coverage.To)
	return
}

func readCheckpoint(ctx context.Context, db rowReader) (Checkpoint, error) {
	var checkpoint Checkpoint
	var kind, from, until *string
	var start, end *int64
	err := db.QueryRowContext(ctx, `
		SELECT import_start_at, covered_from, covered_to, pending_kind, pending_from,
		       pending_until, pending_start, pending_end, last_attempt_at, last_success_at, last_error
		FROM sync_checkpoint WHERE id = 1`).Scan(
		&checkpoint.ImportStartAt, &checkpoint.Coverage.From, &checkpoint.Coverage.To, &kind, &from,
		&until, &start, &end, &checkpoint.LastAttemptAt, &checkpoint.LastSuccessAt, &checkpoint.LastError)
	if err != nil {
		return checkpoint, err
	}
	if kind != nil {
		first, err := calendar.ParseDate(*from)
		if err != nil {
			return checkpoint, err
		}
		last, err := calendar.ParseDate(*until)
		if err != nil {
			return checkpoint, err
		}
		checkpoint.Pending = &Window{Kind: *kind, From: first, Until: last, Start: *start, End: *end}
	}
	return checkpoint, nil
}

func (s *Store) LoadSyncCheckpoint(ctx context.Context) (Checkpoint, error) {
	return readCheckpoint(ctx, s.db)
}

func (s *Store) BeginSyncAttempt(ctx context.Context, at int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sync_checkpoint SET last_attempt_at = ? WHERE id = 1", at)
	return err
}

func (s *Store) SavePendingWindow(ctx context.Context, w Window) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE sync_checkpoint SET pending_kind = ?, pending_from = ?, pending_until = ?,
			pending_start = ?, pending_end = ? WHERE id = 1`,
		w.Kind, w.From.Format(calendar.DateLayout), w.Until.Format(calendar.DateLayout), w.Start, w.End)
	return err
}

func (s *Store) RecordSyncFailure(ctx context.Context, code string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sync_checkpoint SET last_error = ? WHERE id = 1", code)
	return err
}

func (s *Store) CommitWindow(ctx context.Context, w Window, rows []ListenInput, successAt int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	checkpoint, err := readCheckpoint(ctx, tx)
	if err != nil {
		return err
	}
	if checkpoint.Pending == nil || *checkpoint.Pending != w {
		return errors.New("commit window does not match the pending checkpoint")
	}
	start, end := w.Start, w.End
	if c := checkpoint.Coverage; c.From != nil {
		if end < *c.From || start > *c.To {
			return errors.New("commit window is disjoint from existing coverage")
		}
		start, end = min(start, *c.From), max(end, *c.To)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM listens WHERE played_at_epoch >= ? AND played_at_epoch < ?", w.Start, w.End); err != nil {
		return err
	}
	if err := insertListens(ctx, tx, w, rows); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE sync_checkpoint SET covered_from = ?, covered_to = ?, last_success_at = ?, last_error = NULL,
			pending_kind = NULL, pending_from = NULL, pending_until = NULL, pending_start = NULL, pending_end = NULL
		WHERE id = 1`, start, end, successAt)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func insertListens(ctx context.Context, tx *sql.Tx, w Window, rows []ListenInput) error {
	listen, err := tx.PrepareContext(ctx, `
		INSERT INTO listens (id, played_at_epoch, title, artists_json, album, duration_seconds)
		VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer listen.Close()
	credit, err := tx.PrepareContext(ctx, "INSERT INTO listen_artists (listen_id, artist) VALUES (?, ?)")
	if err != nil {
		return err
	}
	defer credit.Close()
	occurrences := make(map[string]int, len(rows))
	for _, row := range rows {
		if row.PlayedAtUnix < w.Start || row.PlayedAtUnix >= w.End {
			return errors.New("listen is outside the commit window")
		}
		key := row.Identity()
		occurrences[key]++
		id := fmt.Sprintf("%s.%d", key, occurrences[key])
		if _, err := listen.ExecContext(ctx, id, row.PlayedAtUnix, row.Title, string(jsonTuple(row.Artists)), row.Album, row.DurationSeconds); err != nil {
			return err
		}
		for _, artist := range row.Artists {
			if _, err := credit.ExecContext(ctx, id, artist); err != nil {
				return err
			}
		}
	}
	return nil
}
