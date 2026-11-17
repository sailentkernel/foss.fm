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
	PollAt     int64
}

func (s *Store) ScheduleSettings(ctx context.Context, id string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO schedules (account_id, sync_due, poll_due, art_due) VALUES (?1, ?2, ?2, ?2)
		ON CONFLICT(account_id) DO UPDATE SET generation = generation + 1,
			sync_due = excluded.sync_due, poll_due = excluded.poll_due, art_due = excluded.art_due,
			manual = 0, retry_until = 0`, id, now.Unix())
	return err
}

func (s *Store) QueueSync(ctx context.Context, id string, now time.Time) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET generation = generation + 1, sync_due = ?1, poll_due = ?1, manual = 1
		WHERE account_id = ?2 AND poll_due > ?1 AND retry_until <= ?1`, now.Unix(), id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *Store) NudgeArtwork(ctx context.Context, id string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET art_due = min(art_due, ?) WHERE account_id = ?`, now.Unix(), id)
	return err
}

const syncClaim = `
	UPDATE schedules SET sync_lease = ?2, manual = 0
	WHERE (SELECT background_paused = 0 FROM server_settings WHERE id = 1)
	AND account_id = (SELECT account_id FROM schedules JOIN accounts ON accounts.id = schedules.account_id
		WHERE banned = 0 AND sync_due <= ?1 AND sync_lease <= ?1 ORDER BY sync_due, account_id LIMIT 1)
	RETURNING account_id, generation, poll_due`
const artClaim = `
	UPDATE schedules SET art_lease = ?2
	WHERE (SELECT background_paused = 0 FROM server_settings WHERE id = 1)
	AND account_id = (SELECT account_id FROM schedules JOIN accounts ON accounts.id = schedules.account_id
		WHERE banned = 0 AND art_due <= ?1 AND art_lease <= ?1 ORDER BY art_due, account_id LIMIT 1)
	RETURNING account_id, generation, poll_due`

func (s *Store) Claim(ctx context.Context, now time.Time, artwork bool) (Job, error) {
	query := syncClaim
	if artwork {
		query = artClaim
	}
	job := Job{Lease: now.Add(60 * time.Second).Unix()}
	err := s.db.QueryRowContext(ctx, query, now.Unix(), job.Lease).Scan(&job.AccountID, &job.Generation, &job.PollAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return job, err
}

func (s *Store) FinishSync(ctx context.Context, job Job, next, poll time.Time, retryUntil int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET
			sync_due = CASE WHEN generation = ?1 THEN ?2 ELSE sync_due END,
			poll_due = CASE WHEN generation = ?1 THEN ?3 ELSE poll_due END,
			retry_until = CASE WHEN generation = ?1 THEN ?6 ELSE retry_until END,
			sync_lease = 0
		WHERE account_id = ?4 AND sync_lease = ?5`, job.Generation, next.Unix(), poll.Unix(), job.AccountID, job.Lease, retryUntil)
	return err
}

func (s *Store) FinishArtwork(ctx context.Context, job Job, next *int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET art_due = CASE WHEN generation = ?1 THEN ?2 ELSE art_due END, art_lease = 0
		WHERE account_id = ?3 AND art_lease = ?4`, job.Generation, next, job.AccountID, job.Lease)
	return err
}

func (s *Store) StartArtwork(ctx context.Context, id string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE schedules SET art_due = ? WHERE account_id = ? AND art_due IS NULL", now.Unix(), id)
	return err
}

func (s *Store) SyncSchedule(ctx context.Context, id string) (manual bool, retry int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT manual, retry_until FROM schedules WHERE account_id = ?", id).Scan(&manual, &retry)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return manual, retry, err
}
