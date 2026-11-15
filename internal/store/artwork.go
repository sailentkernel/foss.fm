package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

var mbid = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func ValidMBID(value string) bool { return mbid.MatchString(value) }

func ArtworkName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

type ArtworkSubject struct {
	Key, Kind, Name string
	Credits         []string
	MBID            string
	Eligible        bool
}

func artworkSubject(kind, name string, credits []string, id string, eligible bool) ArtworkSubject {
	key := []any{kind, id}
	if id == "" {
		normalized := make([]string, 0, len(credits))
		for _, credit := range credits {
			normalized = append(normalized, ArtworkName(credit))
		}
		slices.Sort(normalized)
		key = []any{kind, ArtworkName(name), slices.Compact(normalized)}
	}
	hash := sha256.Sum256(jsonTuple(key))
	return ArtworkSubject{Key: hex.EncodeToString(hash[:]), Kind: kind, Name: name, Credits: credits, MBID: id, Eligible: eligible}
}

type Artwork struct {
	Key, Mode, State, Credit, License, LicenseURL, SourceURL, PinnedMBID string
	Revision                                                             int64
	HasImage                                                             bool
}

type ArtworkBatch struct {
	Albums, Artists map[string]Artwork
}

// LookupArtwork queues only identities referenced by the source's covered history.
func (s *Store) LookupArtwork(ctx context.Context, albumIDs, artistNames []string, now int64) (ArtworkBatch, error) {
	batch := ArtworkBatch{Albums: map[string]Artwork{}, Artists: map[string]Artwork{}}
	err := s.write(ctx, func(tx *sql.Tx) error {
		albums, artists, err := artworkSubjects(ctx, tx, albumIDs, artistNames)
		if err != nil {
			return err
		}
		unique := make(map[string]ArtworkSubject, len(albums)+len(artists))
		for _, subjects := range []map[string]ArtworkSubject{albums, artists} {
			for _, subject := range subjects {
				if earlier, exists := unique[subject.Key]; !exists || !earlier.Eligible {
					unique[subject.Key] = subject
				}
			}
		}
		if len(unique) == 0 {
			return nil
		}
		subjects := make([]ArtworkSubject, 0, len(unique))
		keys := make([]string, 0, len(unique))
		for key, subject := range unique {
			subjects = append(subjects, subject)
			keys = append(keys, key)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO artwork (key, kind, name, credits_json, source_mbid, eligible, state, next_attempt)
			SELECT value->>'Key', value->>'Kind', value->>'Name', value->'Credits', value->>'MBID', value->>'Eligible',
				CASE WHEN value->>'Eligible' THEN 'pending' ELSE 'missing' END,
				CASE WHEN value->>'Eligible' THEN ? END
			FROM json_each(?) WHERE true
			ON CONFLICT(key) DO UPDATE SET eligible = 1, credits_json = excluded.credits_json,
				state = CASE WHEN mode = 'auto' AND pinned_mbid = '' THEN 'pending' ELSE state END,
				next_attempt = CASE WHEN mode = 'auto' AND pinned_mbid = '' THEN excluded.next_attempt ELSE next_attempt END
			WHERE artwork.eligible = 0 AND excluded.eligible = 1`, now, string(jsonTuple(subjects)))
		if err != nil {
			return err
		}
		items, err := readArtwork(ctx, tx, keys)
		if err != nil {
			return err
		}
		for id, subject := range albums {
			batch.Albums[id] = items[subject.Key]
		}
		for name, subject := range artists {
			batch.Artists[name] = items[subject.Key]
		}
		return nil
	})
	return batch, err
}

func artworkSubjects(ctx context.Context, tx *sql.Tx, albumIDs, artistNames []string) (map[string]ArtworkSubject, map[string]ArtworkSubject, error) {
	albums := make(map[string]ArtworkSubject, len(albumIDs))
	artists := make(map[string]ArtworkSubject, len(artistNames))
	rows, err := tx.QueryContext(ctx, `
		SELECT id, album, album_artists_json, release_mbid, artists_json FROM covered_listens
		WHERE album IS NOT NULL AND id IN (SELECT value FROM json_each(?))`, string(jsonTuple(albumIDs)))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, albumArtists, releaseID, trackArtists string
		var credits []string
		if err := rows.Scan(&id, &title, &albumArtists, &releaseID, &trackArtists); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(albumArtists), &credits); err != nil {
			return nil, nil, err
		}
		eligible := len(credits) != 0 || releaseID != ""
		if len(credits) == 0 {
			// Identify legacy entries for local overrides. Do not submit
			// track credits as evidence of an album's artist.
			if err := json.Unmarshal([]byte(trackArtists), &credits); err != nil {
				return nil, nil, err
			}
		}
		albums[id] = artworkSubject("album", title, credits, releaseID, eligible)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT DISTINCT artist FROM listen_artists JOIN covered_listens ON listen_id = id
		WHERE artist IN (SELECT value FROM json_each(?))`, string(jsonTuple(artistNames)))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, nil, err
		}
		artists[name] = artworkSubject("artist", name, nil, "", true)
	}
	return albums, artists, rows.Err()
}

func readArtwork(ctx context.Context, tx *sql.Tx, keys []string) (map[string]Artwork, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT key, mode, state, credit, license, license_url, source_url, pinned_mbid, revision, image IS NOT NULL
		FROM artwork WHERE key IN (SELECT value FROM json_each(?))`, string(jsonTuple(keys)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]Artwork, len(keys))
	for rows.Next() {
		var item Artwork
		if err := rows.Scan(&item.Key, &item.Mode, &item.State, &item.Credit, &item.License, &item.LicenseURL, &item.SourceURL,
			&item.PinnedMBID, &item.Revision, &item.HasImage); err != nil {
			return nil, err
		}
		items[item.Key] = item
	}
	return items, rows.Err()
}

type ArtworkJob struct {
	ArtworkSubject
	Failures int
	Revision int64
}

func (s *Store) NextArtwork(ctx context.Context, now int64) (*ArtworkJob, error) {
	var job ArtworkJob
	var credits string
	err := s.db.QueryRowContext(ctx, `
		SELECT key, kind, name, credits_json, coalesce(nullif(pinned_mbid, ''), source_mbid), failures, revision
		FROM artwork WHERE mode = 'auto' AND next_attempt <= ? ORDER BY next_attempt, key LIMIT 1`, now).
		Scan(&job.Key, &job.Kind, &job.Name, &credits, &job.MBID, &job.Failures, &job.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, json.Unmarshal([]byte(credits), &job.Credits)
}

type ArtworkResult struct {
	MBID, MIME, Credit, License, LicenseURL, SourceURL string
	Image                                              []byte
}

func (s *Store) FinishArtwork(ctx context.Context, job ArtworkJob, result ArtworkResult, state string, next *int64, failures int) error {
	return s.exec(ctx, `
		UPDATE artwork SET resolved_mbid = ?, mime = ?, credit = ?, license = ?, license_url = ?, source_url = ?,
			image = ?, state = ?, next_attempt = ?, failures = ?, revision = revision + 1
		WHERE key = ? AND revision = ? AND mode = 'auto'`,
		result.MBID, result.MIME, result.Credit, result.License, result.LicenseURL, result.SourceURL,
		result.Image, state, next, failures, job.Key, job.Revision)
}

func (s *Store) OverrideArtwork(ctx context.Context, key, mode, pin, mime string, image []byte, now int64) (bool, error) {
	var updated string
	err := s.write(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			UPDATE artwork SET mode = ?1, pinned_mbid = ?2, mime = ?3, image = ?4, resolved_mbid = '',
				credit = '', license = '', license_url = '', source_url = '', failures = 0, revision = revision + 1,
				state = CASE WHEN ?1 = 'local' THEN 'ready'
					WHEN ?1 = 'auto' AND (eligible = 1 OR ?2 <> '') THEN 'pending' ELSE 'missing' END,
				next_attempt = CASE WHEN ?1 = 'auto' AND (eligible = 1 OR ?2 <> '') THEN ?5 END
			WHERE key = ?6 RETURNING key`, mode, pin, mime, image, now, key).Scan(&updated)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ArtworkImage(ctx context.Context, key string, revision int64) ([]byte, string, error) {
	var mime string
	var image []byte
	err := s.db.QueryRowContext(ctx, "SELECT image, mime FROM artwork WHERE key = ? AND revision = ? AND image IS NOT NULL",
		key, revision).Scan(&image, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	return image, mime, err
}
