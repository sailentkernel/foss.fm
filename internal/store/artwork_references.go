package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Check only jobs affected by the previous credits. The revision change in
// retainArtwork also invalidates a result already in flight during the edit.
func retireListenArtwork(ctx context.Context, tx *sql.Tx, prior ListenInput) error {
	var subjects []ArtworkSubject
	for _, name := range prior.Artists {
		subjects = append(subjects, artworkSubject("artist", name, nil, "", true))
	}
	if prior.Album != nil {
		subjects = append(subjects, artworkSubject("album", *prior.Album, albumCredits(prior), prior.ReleaseMBID, true))
	}
	for _, subject := range subjects {
		var queued bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM artwork WHERE key = ? AND "+artworkDue+")", subject.Key).Scan(&queued); err != nil {
			return err
		}
		if queued {
			if _, err := retainArtwork(ctx, tx, subject); err != nil {
				return err
			}
		}
	}
	return nil
}

// Use the indexed artist, release and album paths for ordinary dispatch.
// The source release identifies the album even when its lookup ID is pinned.
func exactArtworkReference(ctx context.Context, db rowReader, subject ArtworkSubject) (bool, error) {
	var found bool
	var row *sql.Row
	switch {
	case subject.Kind == "artist":
		row = db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM sync_checkpoint CROSS JOIN listen_artists
			WHERE id = 1 AND artist = ? AND artist_played_at >= covered_from AND artist_played_at < covered_to)`, subject.Name)
	case subject.MBID != "":
		row = db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM covered_listens WHERE album IS NOT NULL AND release_mbid <> '' AND release_mbid = ?)`, subject.MBID)
	default:
		row = db.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM covered_listens WHERE album IS NOT NULL AND release_mbid = '' AND album = ? AND `+albumCreditsSQL+` = ?)`,
			subject.Name, string(jsonTuple(subject.Credits)))
	}
	err := row.Scan(&found)
	return found, err
}

func retainArtwork(ctx context.Context, tx *sql.Tx, subject ArtworkSubject) (bool, error) {
	if found, err := exactArtworkReference(ctx, tx, subject); err != nil || found {
		return found, err
	}
	// Another spelling or credit order can share the same normalized key.
	if subject.MBID == "" {
		found, err := normalizedArtworkReference(ctx, tx, subject)
		if err != nil || found {
			return found, err
		}
	}
	// Keep the image, pin and overrides. A future import can reactivate the key.
	_, err := tx.ExecContext(ctx, `UPDATE artwork SET next_attempt = NULL, failures = 0,
		provider_issue = '', revision = revision + 1, scan_id = 0,
		state = CASE WHEN image IS NULL THEN 'missing' ELSE 'ready' END
		WHERE key = ? AND `+artworkDue, subject.Key)
	return false, err
}

func normalizedArtworkReference(ctx context.Context, tx *sql.Tx, subject ArtworkSubject) (bool, error) {
	query := `SELECT DISTINCT album, ` + albumCreditsSQL + ` FROM covered_listens
		WHERE album IS NOT NULL AND release_mbid = ''`
	if subject.Kind == "artist" {
		query = `SELECT DISTINCT artist, '[]' FROM sync_checkpoint CROSS JOIN listen_artists
			WHERE id = 1 AND artist_played_at >= covered_from AND artist_played_at < covered_to`
	}
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	target := ArtworkName(subject.Name)
	for rows.Next() {
		var name, encoded string
		if err := rows.Scan(&name, &encoded); err != nil {
			return false, err
		}
		if ArtworkName(name) != target {
			continue
		}
		var credits []string
		if err := json.Unmarshal([]byte(encoded), &credits); err != nil {
			return false, err
		}
		if artworkSubject(subject.Kind, name, credits, "", true).Key == subject.Key {
			return true, nil
		}
	}
	return false, rows.Err()
}
