package accounts

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Limit struct {
	Key    string
	Window time.Duration
	Max    int
}

// Take shares a budget between every request that reaches this account store.
// Denied requests do not inflate counters or allocate keys in later rules.
func (s *Store) Take(ctx context.Context, now time.Time, limits ...Limit) (time.Duration, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, l := range limits {
		width := int64(l.Window / time.Second)
		start := now.Unix() / width * width
		end := start + width
		var attempts int
		err := tx.QueryRowContext(ctx, `
			INSERT INTO rate_limits (key, window_start, expires_at, attempts) VALUES (?, ?, ?, 1)
			ON CONFLICT(key, window_start) DO UPDATE SET attempts = attempts + 1 WHERE attempts < ?
			RETURNING attempts`, l.Key, start, end, l.Max).Scan(&attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return time.Duration(end-now.Unix()) * time.Second, nil
		}
		if err != nil {
			return 0, err
		}
	}
	return 0, tx.Commit()
}

func (s *Store) Clean(ctx context.Context, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM rate_limits WHERE expires_at <= ?", now.Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", now.Unix())
	return err
}
