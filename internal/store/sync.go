package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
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
	Revision      int64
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
		       pending_until, pending_start, pending_end, last_attempt_at, last_success_at, last_error, commit_revision
		FROM sync_checkpoint WHERE id = 1`).Scan(
		&checkpoint.ImportStartAt, &checkpoint.Coverage.From, &checkpoint.Coverage.To, &kind, &from,
		&until, &start, &end, &checkpoint.LastAttemptAt, &checkpoint.LastSuccessAt, &checkpoint.LastError, &checkpoint.Revision)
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

func (s *Store) SavePendingWindow(ctx context.Context, w Window) error {
	return s.exec(ctx, `
		UPDATE sync_checkpoint SET pending_kind = ?, pending_from = ?, pending_until = ?,
			pending_start = ?, pending_end = ? WHERE id = 1`,
		w.Kind, w.From.Format(calendar.DateLayout), w.Until.Format(calendar.DateLayout), w.Start, w.End)
}

func (s *Store) CommitWindow(ctx context.Context, w Window, rows []ListenInput, successAt int64) error {
	return s.write(ctx, func(tx *sql.Tx) error { return commitWindow(ctx, tx, w, rows, successAt) })
}

func commitWindow(ctx context.Context, tx *sql.Tx, w Window, rows []ListenInput, successAt int64) error {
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
	if err := rebuildListenRollups(ctx, tx); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE sync_checkpoint SET covered_from = ?, covered_to = ?, last_success_at = ?, last_error = NULL, commit_revision = commit_revision + 1,
			pending_kind = NULL, pending_from = NULL, pending_until = NULL, pending_start = NULL, pending_end = NULL
		WHERE id = 1`, start, end, successAt)
	return err
}

func insertListens(ctx context.Context, tx *sql.Tx, w Window, rows []ListenInput) error {
	for _, row := range rows {
		if row.PlayedAtUnix < w.Start || row.PlayedAtUnix >= w.End {
			return errors.New("listen is outside the commit window")
		}
	}
	_, err := insertListenRows(ctx, tx, rows, "")
	return err
}

func insertListenRows(ctx context.Context, tx *sql.Tx, rows []ListenInput, service string) (int, error) {
	statement := `
		INSERT INTO listens (id, played_at_epoch, title, artists_json, album, duration_seconds, album_artists_json, release_mbid, track_length_seconds)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	var match *sql.Stmt
	var remaining map[importEvent]int
	if service != "" {
		statement += " ON CONFLICT (id) DO NOTHING"
		var err error
		match, err = tx.PrepareContext(ctx, `
			SELECT artists_json FROM listens WHERE played_at_epoch = ? AND viewer_lower(CAST(title AS BLOB)) = ?`)
		if err != nil {
			return 0, err
		}
		defer match.Close()
		remaining = make(map[importEvent]int, len(rows))
	}
	listen, err := tx.PrepareContext(ctx, statement)
	if err != nil {
		return 0, err
	}
	defer listen.Close()
	credit, err := tx.PrepareContext(ctx, "INSERT INTO listen_artists (listen_id, artist, artist_played_at) VALUES (?, ?, ?)")
	if err != nil {
		return 0, err
	}
	defer credit.Close()
	occurrences := make(map[string]int, len(rows))
	added := 0
	for _, row := range rows {
		var key string
		if match != nil {
			event := eventForImport(row)
			saved, known := remaining[event]
			if !known {
				saved, err = event.countSaved(ctx, match)
				if err != nil {
					return 0, err
				}
				remaining[event] = saved
			}
			key = fmt.Sprintf("%x", sha256.Sum256(jsonTuple([]any{"history-import", event.at, event.title, event.artists})))
			if saved > 0 {
				remaining[event] = saved - 1
				occurrences[key]++
				continue
			}
		} else {
			key = row.Identity()
		}
		occurrences[key]++
		id := fmt.Sprintf("%s.%d", key, occurrences[key])
		result, err := listen.ExecContext(ctx, id, row.PlayedAtUnix, row.Title, string(jsonTuple(row.Artists)), row.Album, row.DurationSeconds,
			string(jsonTuple(row.AlbumArtists)), row.ReleaseMBID, row.TrackLengthSeconds)
		if err != nil {
			return 0, err
		}
		if service != "" {
			count, err := result.RowsAffected()
			if err != nil {
				return 0, err
			}
			if count == 0 {
				continue
			}
		}
		for _, artist := range row.Artists {
			if _, err := credit.ExecContext(ctx, id, artist, row.PlayedAtUnix); err != nil {
				return 0, err
			}
		}
		added++
	}
	return added, nil
}
