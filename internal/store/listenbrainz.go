package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type ListenBrainzListen struct {
	ListenInput
	RecordingKey  string
	PlayedMS      *int64
	TrackLengthMS *int64
	Metadata      json.RawMessage
}

func (s *Store) SubmitListens(ctx context.Context, rows []ListenBrainzListen, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		occurrences := make(map[string]int, len(rows))
		changed := false
		for _, row := range rows {
			key := fmt.Sprintf("%x", sha256.Sum256(jsonTuple([]any{"listenbrainz", row.PlayedAtUnix, row.RecordingKey})))
			occurrences[key]++
			id := fmt.Sprintf("%s.%d", key, occurrences[key])
			result, err := tx.ExecContext(ctx, `
				INSERT INTO listens (id, played_at_epoch, title, artists_json, album, album_artists_json,
					release_mbid, duration_played_ms, track_length_ms, listenbrainz_metadata)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (id) DO NOTHING`, id, row.PlayedAtUnix, row.Title, string(jsonTuple(row.Artists)),
				row.Album, string(jsonTuple(row.AlbumArtists)), row.ReleaseMBID, row.PlayedMS, row.TrackLengthMS, string(row.Metadata))
			if err != nil {
				return err
			}
			inserted, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if inserted == 0 {
				continue
			}
			changed = true
			for _, artist := range row.Artists {
				if _, err := tx.ExecContext(ctx, "INSERT INTO listen_artists (listen_id, artist, artist_played_at) VALUES (?, ?, ?)", id, artist, row.PlayedAtUnix); err != nil {
					return err
				}
			}
		}
		if changed {
			return updateLocalCoverage(ctx, tx, now)
		}
		return nil
	})
}

func (s *Store) SetPlayingNow(ctx context.Context, metadata json.RawMessage, expires time.Time) error {
	return s.exec(ctx, `
		INSERT INTO playing_now (id, track_metadata, expires_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET track_metadata = excluded.track_metadata, expires_at = excluded.expires_at`,
		string(metadata), expires.Unix())
}

func (s *Store) PlayingNow(ctx context.Context, now time.Time) (json.RawMessage, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT track_metadata FROM playing_now WHERE expires_at > ?", now.Unix()).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return json.RawMessage(value), err
}

// ClearPlayingNow reports a false match only when another client owns the current status.
func (s *Store) ClearPlayingNow(ctx context.Context, now time.Time, client string) (bool, error) {
	var mismatch bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM playing_now WHERE expires_at > ? AND ? <> ''
				AND coalesce(json_extract(track_metadata, '$.additional_info.submission_client'), '') <> ?)`,
			now.Unix(), client, client).Scan(&mismatch); err != nil {
			return err
		}
		if mismatch {
			return nil
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM playing_now")
		return err
	})
	return !mismatch, err
}
