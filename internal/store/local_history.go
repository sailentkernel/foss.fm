package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/sailentkernel/navidrome-viewer/migrations"
)

type LocalSettings struct {
	Timezone      string
	OnlineArtwork bool
}

func (s *Store) InitializeLocalHistory(ctx context.Context, settings LocalSettings) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			INSERT INTO local_history_settings (id, timezone, online_artwork) VALUES (1, ?, ?)
			ON CONFLICT (id) DO NOTHING`, settings.Timezone, settings.OnlineArtwork)
		if err != nil {
			return err
		}
		inserted, err := result.RowsAffected()
		if err != nil || inserted == 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sync_checkpoint (id, source_url, source_timezone, import_start_at)
			VALUES (1, 'viewer:local', 'UTC', 0) ON CONFLICT (id) DO NOTHING`); err != nil {
			return err
		}
		return updateLocalCoverage(ctx, tx, time.Time{})
	})
}

func (s *Store) LocalSettings(ctx context.Context) (settings LocalSettings, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT timezone, online_artwork FROM local_history_settings WHERE id = 1").
		Scan(&settings.Timezone, &settings.OnlineArtwork)
	return
}

func (s *Store) SaveLocalSettings(ctx context.Context, settings LocalSettings) error {
	return s.exec(ctx, "UPDATE local_history_settings SET timezone = ?, online_artwork = ? WHERE id = 1",
		settings.Timezone, settings.OnlineArtwork)
}

func (s *Store) LegacyArtworkEnabled(ctx context.Context) (bool, error) {
	return legacyArtworkEnabled(ctx, s.db)
}

func LegacyArchiveArtworkEnabled(ctx context.Context, path string) (bool, error) {
	uri := archiveURI(path)
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return false, err
	}
	defer db.Close()
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version == 1 {
		return false, err
	}
	return legacyArtworkEnabled(ctx, db)
}

func legacyArtworkEnabled(ctx context.Context, db *sql.DB) (bool, error) {
	var enabled bool
	err := db.QueryRowContext(ctx, "SELECT online_artwork FROM source_settings WHERE id = 1").Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return enabled, err
}

func archiveURI(path string) string {
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	return uri.String()
}

// ScrubLegacyArchive removes retired credentials from an archive in an account's
// data directory after its history has been copied. External backups are separate.
func ScrubLegacyArchive(ctx context.Context, path string) error {
	read, err := sql.Open("sqlite", archiveURI(path))
	if err != nil {
		return err
	}
	var columns int
	err = read.QueryRowContext(ctx, `
		SELECT count(*) FROM pragma_table_info('source_settings')
		WHERE name IN ('basic_username', 'basic_password')`).Scan(&columns)
	read.Close()
	if err != nil || columns == 0 {
		return err
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "VACUUM"); err != nil {
		return err
	}
	body, err := migrations.Files.ReadFile("00007_drop_legacy_credentials.sql")
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err := runTransaction(tx, err, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, string(body))
		return err
	}); err != nil {
		return err
	}
	return truncateWAL(ctx, conn)
}

// updateLocalCoverage keeps the existing API's bounds and revision meaningful
// after polling is retired. Existing recorded coverage and listens are preserved.
func updateLocalCoverage(ctx context.Context, tx *sql.Tx, now time.Time) error {
	var first, last *int64
	err := tx.QueryRowContext(ctx, "SELECT (SELECT min(played_at_epoch) FROM listens), (SELECT max(played_at_epoch) FROM listens)").
		Scan(&first, &last)
	if err != nil {
		return err
	}
	var from, to, received *int64
	if first != nil {
		start := time.Unix(*first, 0).UTC().Truncate(24 * time.Hour).Unix()
		end := time.Unix(*last, 0).UTC().Truncate(24*time.Hour).AddDate(0, 0, 1).Unix()
		from, to = &start, &end
	}
	if !now.IsZero() {
		epoch := now.Unix()
		received = &epoch
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE sync_checkpoint SET
			import_start_at = coalesce(min(covered_from, ?1), covered_from, ?1, import_start_at),
			covered_from = coalesce(min(covered_from, ?1), covered_from, ?1),
			covered_to = coalesce(max(covered_to, ?2), covered_to, ?2),
			last_success_at = coalesce(?3, last_success_at), last_attempt_at = NULL, last_error = NULL,
			pending_kind = NULL, pending_from = NULL, pending_until = NULL, pending_start = NULL, pending_end = NULL,
			commit_revision = commit_revision + 1
		WHERE id = 1`, from, to, received)
	return err
}

// MergeLegacyHistory copies an account archive exactly once, preserving original
// listen IDs, credits and artwork. Both the copy and its marker commit together.
func (s *Store) MergeLegacyHistory(ctx context.Context, path, filename string) error {
	var migrated bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM migrated_histories WHERE filename = ?)", filename).Scan(&migrated)
	if err != nil || migrated {
		return err
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS legacy_history", archiveURI(path)); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if _, err := conn.ExecContext(cleanup, "DETACH DATABASE legacy_history"); err != nil {
			// Prevent a connection with an attached archive from returning to the pool.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "INSERT INTO migrated_histories VALUES (?) ON CONFLICT DO NOTHING", filename)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil || inserted == 0 {
		return err
	}
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA legacy_history.user_version").Scan(&version); err != nil {
		return err
	}
	if version < 1 || version > 13 {
		return fmt.Errorf("unsupported archive schema version %d", version)
	}
	fields := "id, played_at_epoch, title, artists_json, album, duration_seconds"
	if version >= 2 {
		fields += ", album_artists_json, release_mbid"
	}
	if version >= 3 {
		fields += ", track_length_seconds"
	}
	if version >= 6 {
		fields += ", duration_played_ms, track_length_ms, listenbrainz_metadata"
	}
	var queries []string
	if version >= 9 {
		var hasDeletedListens bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM legacy_history.sqlite_schema WHERE type = 'table' AND name = 'deleted_listens')
		`).Scan(&hasDeletedListens); err != nil {
			return err
		}
		if hasDeletedListens {
			queries = append(queries,
				"INSERT INTO main.deleted_listens SELECT id FROM legacy_history.deleted_listens WHERE true ON CONFLICT DO NOTHING",
				"DELETE FROM main.listens WHERE id IN (SELECT id FROM legacy_history.deleted_listens)",
			)
		}
	}
	queries = append(queries,
		"INSERT INTO main.listens ("+fields+") SELECT "+fields+" FROM legacy_history.listens WHERE true ON CONFLICT (id) DO NOTHING",
		`INSERT INTO main.listen_artists (listen_id, artist, artist_played_at)
			SELECT credits.listen_id, credits.artist, listens.played_at_epoch
			FROM legacy_history.listen_artists AS credits JOIN main.listens ON id = credits.listen_id
			WHERE true ON CONFLICT DO NOTHING`,
	)
	if version >= 2 {
		const identity = "key, kind, name, credits_json, source_mbid, pinned_mbid, resolved_mbid, eligible, mode"
		const saved = "revision, image, mime, credit, license, license_url, source_url"
		fields := identity + ", state, next_attempt, failures, " + saved
		selectFields := fields
		if version >= 13 {
			fields += ", wikidata_id, release_group_id, release_artist_id, provider_issue"
			selectFields = fields
		} else {
			const unresolved = "mode = 'auto' AND image IS NULL AND eligible = 1 AND pinned_mbid = ''"
			selectFields = identity + ", CASE WHEN " + unresolved + " THEN 'pending' ELSE state END, " +
				"CASE WHEN (" + unresolved + ") OR (mode = 'auto' AND kind = 'artist' AND image IS NOT NULL) THEN 0 ELSE next_attempt END, " +
				"CASE WHEN " + unresolved + " THEN 0 ELSE failures END, " + saved
		}
		queries = append(queries, "INSERT INTO main.artwork ("+fields+") SELECT "+selectFields+
			" FROM legacy_history.artwork WHERE true ON CONFLICT (key) DO NOTHING")
	}
	for _, query := range queries {
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	if err := rebuildListenRollups(ctx, tx); err != nil {
		return err
	}
	if err := updateLocalCoverage(ctx, tx, time.Time{}); err != nil {
		return err
	}
	return tx.Commit()
}

type HistoryStatus struct {
	Coverage    Coverage
	Revision    int64
	LastWriteAt *int64
}

func (s *Store) LoadHistoryStatus(ctx context.Context) (HistoryStatus, error) {
	return readHistoryStatus(ctx, s.db)
}

func readHistoryStatus(ctx context.Context, db rowReader) (status HistoryStatus, err error) {
	err = db.QueryRowContext(ctx, "SELECT covered_from, covered_to, commit_revision, last_success_at FROM sync_checkpoint WHERE id = 1").
		Scan(&status.Coverage.From, &status.Coverage.To, &status.Revision, &status.LastWriteAt)
	return
}
