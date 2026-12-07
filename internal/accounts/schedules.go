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
	Scan       bool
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
		RETURNING account_id, generation, art_scan`, now.Unix(), job.Lease).Scan(&job.AccountID, &job.Generation, &job.Scan)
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

var ErrArtworkDisabled = errors.New("online artwork is disabled")

type ArtworkBackfill struct {
	LibrariesToScan int64 `json:"libraries_to_scan"`
	DueLibraries    int64 `json:"due_libraries"`
}

func (s *Store) ArtworkBackfill(ctx context.Context, now int64) (ArtworkBackfill, error) {
	return readArtworkBackfill(ctx, s.db, now)
}

func readArtworkBackfill(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, now int64) (result ArtworkBackfill, err error) {
	err = db.QueryRowContext(ctx, `
		SELECT count(*) FILTER (WHERE art_scan = 1),
			count(*) FILTER (WHERE art_scan = 0 AND art_due <= ?)
		FROM schedules JOIN accounts ON id = account_id WHERE banned = 0`, now+2).
		Scan(&result.LibrariesToScan, &result.DueLibraries)
	return
}

// StartArtworkBackfill records one durable discovery job per active library.
func (s *Store) StartArtworkBackfill(ctx context.Context, now int64) (ArtworkBackfill, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArtworkBackfill{}, err
	}
	defer tx.Rollback()
	var online bool
	if err := tx.QueryRowContext(ctx, "SELECT online_artwork FROM server_settings WHERE id = 1").Scan(&online); err != nil {
		return ArtworkBackfill{}, err
	}
	if !online {
		return ArtworkBackfill{}, ErrArtworkDisabled
	}
	status, err := readArtworkBackfill(ctx, tx, now)
	if err != nil || status.LibrariesToScan != 0 {
		return status, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO schedules (account_id, sync_due, poll_due, art_due, art_scan)
		SELECT id, 0, 0, ?1, 1 FROM accounts WHERE banned = 0
		ON CONFLICT (account_id) DO UPDATE SET art_scan = 1, generation = generation + 1,
			art_due = min(coalesce(art_due, excluded.art_due), excluded.art_due)`, now); err != nil {
		return ArtworkBackfill{}, err
	}
	result, err := readArtworkBackfill(ctx, tx, now)
	if err != nil {
		return ArtworkBackfill{}, err
	}
	return result, tx.Commit()
}

func (s *Store) FinishArtworkScan(ctx context.Context, job Job) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET art_scan = 0 WHERE account_id = ? AND art_lease = ?`, job.AccountID, job.Lease)
	return err
}
