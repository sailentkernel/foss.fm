package store

import (
	"context"
	"database/sql"
	"errors"
)

type SourceIdentity struct {
	URL, Timezone string
}

type SourceSettings struct {
	ImportStartDate          *string
	OnlineArtwork            bool
	SyncIntervalSeconds      int
	BasicUser, BasicPassword string
}

func (s *Store) SourceIdentity(ctx context.Context) (*SourceIdentity, error) {
	return sourceIdentity(ctx, s.db, "SELECT source_url, source_timezone FROM sync_checkpoint WHERE id = 1")
}

func (s *Store) ActiveSource(ctx context.Context) (*SourceIdentity, error) {
	return sourceIdentity(ctx, s.db, "SELECT source_url, source_timezone FROM active_source WHERE id = 1")
}

func sourceIdentity(ctx context.Context, db rowReader, query string) (*SourceIdentity, error) {
	var id SourceIdentity
	err := db.QueryRowContext(ctx, query).Scan(&id.URL, &id.Timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &id, err
}

func (s *Store) SelectSource(ctx context.Context, id SourceIdentity) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO active_source (id, source_url, source_timezone) VALUES (1, ?, ?)
			ON CONFLICT (id) DO UPDATE SET source_url = excluded.source_url, source_timezone = excluded.source_timezone`, id.URL, id.Timezone); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM file_history_selected WHERE id = 1")
		return err
	})
}

func (s *Store) FilesSelected(ctx context.Context) (selected bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM file_history_selected WHERE id = 1)").Scan(&selected)
	return
}

func (s *Store) SelectFiles(ctx context.Context) error {
	return s.exec(ctx, "INSERT INTO file_history_selected (id) VALUES (1) ON CONFLICT (id) DO NOTHING")
}

func (s *Store) LoadSourceSettings(ctx context.Context) (*SourceSettings, error) {
	var settings SourceSettings
	err := s.db.QueryRowContext(ctx, "SELECT import_start_date, online_artwork, coalesce(sync_interval_seconds, 0), basic_username, basic_password FROM source_settings WHERE id = 1").
		Scan(&settings.ImportStartDate, &settings.OnlineArtwork, &settings.SyncIntervalSeconds, &settings.BasicUser, &settings.BasicPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &settings, err
}

func (s *Store) SaveSource(ctx context.Context, id SourceIdentity, settings SourceSettings, floor int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		saved, err := sourceIdentity(ctx, tx, "SELECT source_url, source_timezone FROM sync_checkpoint WHERE id = 1")
		if err != nil {
			return err
		}
		switch {
		case saved == nil:
			_, err = tx.ExecContext(ctx, `
				INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at)
				VALUES (1, ?, ?, ?)`, id.URL, id.Timezone, floor)
		case *saved != id:
			return errors.New("source identity does not match this history database")
		default:
			_, err = tx.ExecContext(ctx, `
				UPDATE sync_checkpoint SET import_start_at = ?1,
					covered_from = CASE WHEN covered_to > ?1 THEN max(covered_from, ?1) END,
					covered_to = CASE WHEN covered_to > ?1 THEN covered_to END,
					last_success_at = CASE WHEN covered_to > ?1 THEN last_success_at END,
					pending_kind = CASE WHEN pending_start >= ?1 THEN pending_kind END,
					pending_from = CASE WHEN pending_start >= ?1 THEN pending_from END,
					pending_until = CASE WHEN pending_start >= ?1 THEN pending_until END,
					pending_start = CASE WHEN pending_start >= ?1 THEN pending_start END,
					pending_end = CASE WHEN pending_start >= ?1 THEN pending_end END,
					commit_revision = commit_revision + 1
				WHERE id = 1 AND import_start_at <> ?1`, floor)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO source_settings (id, import_start_date, online_artwork, sync_interval_seconds, basic_username, basic_password) VALUES (1, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET import_start_date = excluded.import_start_date,
				online_artwork = excluded.online_artwork, sync_interval_seconds = excluded.sync_interval_seconds,
				basic_username = excluded.basic_username, basic_password = excluded.basic_password`, settings.ImportStartDate, settings.OnlineArtwork,
			settings.SyncIntervalSeconds, settings.BasicUser, settings.BasicPassword)
		return err
	})
}
