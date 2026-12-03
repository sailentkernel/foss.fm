package accounts

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Job struct {
	AccountID  string
	Generation int64
	Lease      int64
}

func (s *Store) NudgeArtwork(ctx context.Context, id string, due, now int64) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO schedules (account_id, sync_due, poll_due, art_due) VALUES (?1, 0, 0, ?2)
		ON CONFLICT (account_id) DO UPDATE SET generation = generation + 1,
			art_due = min(coalesce(art_due, excluded.art_due), excluded.art_due)
		WHERE art_due IS NULL OR art_due > excluded.art_due OR (art_lease > ?3 AND excluded.art_due <= ?3)`, id, due, now)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count != 0, err
}

func (s *Store) ClaimArtwork(ctx context.Context, now time.Time) (Job, error) {
	job := Job{Lease: now.Add(time.Minute).Unix()}
	err := s.db.QueryRowContext(ctx, `
		UPDATE schedules SET art_lease = ?2
		WHERE (SELECT background_paused = 0 AND online_artwork = 1 FROM server_settings WHERE id = 1)
		AND account_id = (SELECT account_id FROM schedules JOIN accounts ON accounts.id = schedules.account_id
			WHERE banned = 0 AND art_due <= ?1 AND art_lease <= ?1 ORDER BY art_due, account_id LIMIT 1)
		RETURNING account_id, generation`, now.Unix(), job.Lease).Scan(&job.AccountID, &job.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return job, err
}

func (s *Store) FinishArtwork(ctx context.Context, job Job, next *int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET art_due = CASE WHEN generation = ?1 THEN ?2 ELSE art_due END, art_lease = 0
		WHERE account_id = ?3 AND art_lease = ?4`, job.Generation, next, job.AccountID, job.Lease)
	return err
}
