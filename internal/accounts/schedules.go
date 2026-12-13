package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type Job struct {
	AccountID  string
	Generation int64
	Lease      int64
	Scan       bool
	ScanID     int64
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

// A history edit may retire jobs before their retry deadline. Refresh the
// worker snapshot without creating new schedules or bypassing storage backoff.
func (s *Store) RefreshArtworkAfterEdit(ctx context.Context, id string, now int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET generation = generation + 1, art_due = min(art_due, ?2)
		WHERE account_id = ?1 AND art_scan_id > 0 AND (art_due > ?2 OR art_lease > ?2)
			AND (art_error = '' OR art_error LIKE 'provider %')
			AND (art_lease > ?2 OR art_progress->>'$.pending' > 0 OR art_progress->>'$.retrying' > 0)`, id, now)
	return err
}

func (s *Store) ClaimArtwork(ctx context.Context, now time.Time) (Job, error) {
	job := Job{Lease: now.Add(time.Minute).Unix()}
	err := s.db.QueryRowContext(ctx, `
		UPDATE schedules SET art_lease = ?2
		WHERE (SELECT background_paused = 0 AND online_artwork = 1 AND artwork_paused = 0 FROM server_settings WHERE id = 1)
		AND account_id = (SELECT account_id FROM schedules JOIN accounts ON accounts.id = schedules.account_id
			WHERE banned = 0 AND art_due <= ?1 AND art_lease <= ?1 ORDER BY art_due, account_id LIMIT 1)
		RETURNING account_id, generation, art_scan, art_scan_id`, now.Unix(), job.Lease).
		Scan(&job.AccountID, &job.Generation, &job.Scan, &job.ScanID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return job, err
}

func (s *Store) FinishArtwork(ctx context.Context, job Job, next *int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET art_due = CASE WHEN generation = ?1 THEN ?2 ELSE art_due END,
			art_lease = 0
		WHERE account_id = ?3 AND art_lease = ?4`, job.Generation, next, job.AccountID, job.Lease)
	return err
}

var ErrArtworkDisabled = errors.New("online artwork is disabled")

type ArtworkBackfill struct {
	store.ArtworkProgress
	ScanID          int64  `json:"scan_id"`
	Paused          bool   `json:"paused"`
	LibrariesToScan int64  `json:"libraries_to_scan"`
	DueLibraries    int64  `json:"due_libraries"`
	FailedLibraries int64  `json:"failed_libraries"`
	Issue           string `json:"issue"`
	ProviderIssue   string `json:"provider_issue"`
}

func (s *Store) ArtworkBackfill(ctx context.Context, now int64) (ArtworkBackfill, error) {
	return readArtworkBackfill(ctx, s.db, now)
}

func readArtworkBackfill(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, now int64) (result ArtworkBackfill, err error) {
	err = db.QueryRowContext(ctx, `
		WITH run AS (SELECT artwork_scan_id AS id, artwork_paused FROM server_settings WHERE id = 1),
		libraries AS (
			SELECT schedules.* FROM schedules JOIN accounts ON accounts.id = account_id
			WHERE banned = 0 AND art_scan_id > 0 AND art_scan_id = (SELECT id FROM run)
		)
		SELECT (SELECT id FROM run), (SELECT artwork_paused FROM run),
			count(*) FILTER (WHERE art_scan = 1),
			count(*) FILTER (WHERE art_scan = 0 AND art_due <= ?1),
			count(*) FILTER (WHERE art_error <> '' AND art_error NOT LIKE 'provider %'),
			CASE WHEN count(*) FILTER (WHERE art_error = 'storage_limit') > 0 THEN 'storage_limit'
				WHEN count(*) FILTER (WHERE art_error = 'store_busy') > 0 THEN 'store_busy'
				WHEN count(*) FILTER (WHERE art_error <> '' AND art_error NOT LIKE 'provider %') > 0 THEN 'store_unavailable' ELSE '' END,
			coalesce(max(substr(art_error, 10)) FILTER (WHERE art_error LIKE 'provider %'), ''),
			coalesce(sum(art_progress->>'$.total'), 0), coalesce(sum(art_progress->>'$.ready'), 0),
			coalesce(sum(art_progress->>'$.missing'), 0), coalesce(sum(art_progress->>'$.pending'), 0),
			coalesce(sum(art_progress->>'$.retrying'), 0), coalesce(sum(art_progress->>'$.skipped'), 0)
		FROM libraries`, now+2).
		Scan(&result.ScanID, &result.Paused, &result.LibrariesToScan, &result.DueLibraries, &result.FailedLibraries, &result.Issue, &result.ProviderIssue,
			&result.Total, &result.Ready, &result.Missing, &result.Pending, &result.Retrying, &result.Skipped)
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
	if err != nil {
		return status, err
	}
	if status.Paused {
		if _, err := tx.ExecContext(ctx, "UPDATE server_settings SET artwork_paused = 0 WHERE id = 1"); err != nil {
			return ArtworkBackfill{}, err
		}
		status.Paused = false
		if status.ScanID > 0 {
			return status, tx.Commit()
		}
	}
	// A deferred provider retry must not block discovery of new imports.
	// QueueLibraryArtwork carries retrying rows forward with their deadlines.
	if (status.LibrariesToScan != 0 || status.Pending != 0) && status.FailedLibraries == 0 {
		return status, err
	}
	var scanID int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE server_settings SET artwork_scan_id = artwork_scan_id + 1 WHERE id = 1 RETURNING artwork_scan_id
	`).Scan(&scanID); err != nil {
		return ArtworkBackfill{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO schedules (account_id, sync_due, poll_due, art_due, art_scan, art_scan_id)
		SELECT id, 0, 0, ?1, 1, ?2 FROM accounts WHERE banned = 0
		ON CONFLICT (account_id) DO UPDATE SET art_scan = 1, art_scan_id = excluded.art_scan_id,
			art_progress = '{}', art_error = '', generation = generation + 1,
			art_due = min(coalesce(art_due, excluded.art_due), excluded.art_due)`, now, scanID); err != nil {
		return ArtworkBackfill{}, err
	}
	result, err := readArtworkBackfill(ctx, tx, now)
	if err != nil {
		return ArtworkBackfill{}, err
	}
	return result, tx.Commit()
}

func (s *Store) PauseArtwork(ctx context.Context, now int64) (ArtworkBackfill, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArtworkBackfill{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE server_settings SET artwork_paused = 1 WHERE id = 1"); err != nil {
		return ArtworkBackfill{}, err
	}
	status, err := readArtworkBackfill(ctx, tx, now)
	if err != nil {
		return ArtworkBackfill{}, err
	}
	return status, tx.Commit()
}

// SaveArtworkProgress snapshots history counts in the shared scheduler database,
// so polling never opens account history databases. A newer scan owns its own rows.
func (s *Store) SaveArtworkProgress(ctx context.Context, job Job, counts *store.ArtworkProgress, scanned bool, issue string) error {
	var payload any
	if counts != nil {
		body, err := json.Marshal(counts)
		if err != nil {
			return err
		}
		payload = string(body)
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE schedules SET art_scan = CASE WHEN ? THEN 0 ELSE art_scan END,
			art_progress = coalesce(?, art_progress), art_error = ?
		WHERE account_id = ? AND art_lease = ? AND art_scan_id = ?`,
		scanned, payload, issue, job.AccountID, job.Lease, job.ScanID)
	return err
}
