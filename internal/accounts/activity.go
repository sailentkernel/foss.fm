package accounts

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

const logCapacity = 2000

type Event struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	Event     string `json:"event"`
	Actor     string `json:"actor"`
	Detail    string `json:"detail"`
	Status    int    `json:"status,omitempty"`
}

// Record logs operational events using controlled names and details. Request
// bodies, arbitrary URLs, upstream messages, and credentials are excluded.
func (s *Store) Record(ctx context.Context, event Event, now time.Time) {
	level := slog.LevelInfo
	if event.Status >= 500 {
		level = slog.LevelError
	} else if event.Event == "background_error" {
		level = slog.LevelWarn
	}
	slog.Log(ctx, level, event.Event, "actor", event.Actor, "detail", event.Detail, "status", event.Status)
	tx, err := s.db.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		err = recordEvent(ctx, tx, event, now, false)
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		slog.Error("could not save foss.fm activity log")
	}
}

func recordEvent(ctx context.Context, tx *sql.Tx, event Event, now time.Time, audit bool) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO activity_log (created_at, event, actor, detail, status, audit) VALUES (?, ?, ?, ?, ?, ?)`,
		now.Unix(), event.Event, event.Actor, event.Detail, event.Status, audit)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		DELETE FROM activity_log WHERE audit = ?1 AND id < (
			SELECT id FROM activity_log WHERE audit = ?1 ORDER BY id DESC LIMIT 1 OFFSET ?2
		)`, audit, logCapacity-1)
	return err
}

func (s *Store) Logs(ctx context.Context, before int64) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, created_at, event, actor, detail, status FROM activity_log
		WHERE id < ? ORDER BY id DESC LIMIT ?`, before, PageSize+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Event, 0, PageSize)
	for rows.Next() {
		var event Event
		var at int64
		if err := rows.Scan(&event.ID, &at, &event.Event, &event.Actor, &event.Detail, &event.Status); err != nil {
			return nil, err
		}
		event.CreatedAt = time.Unix(at, 0).UTC().Format(time.RFC3339)
		result = append(result, event)
	}
	return result, rows.Err()
}
