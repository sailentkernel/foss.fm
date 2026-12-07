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

const visibleArtworkPriority int64 = 1 << 60

func ValidMBID(value string) bool { return mbid.MatchString(value) }

func ArtworkName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

type ArtworkSubject struct {
	Key, Kind, Name string
	Credits         []string
	MBID            string
	Eligible        bool
	Priority        int64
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
	Revision, Priority                                                   int64
	HasImage, Eligible                                                   bool
	NextAttempt                                                          *int64
}

type ArtworkBatch struct {
	Albums, Artists map[string]Artwork
	QueueError      error
}

// LookupArtwork queues only identities referenced by the source's covered history.
func (s *Store) LookupArtwork(ctx context.Context, albumIDs, artistNames []string, now int64, queue bool) (ArtworkBatch, error) {
	batch := ArtworkBatch{Albums: map[string]Artwork{}, Artists: map[string]Artwork{}}
	var albums, artists map[string]ArtworkSubject
	unique := make(map[string]ArtworkSubject, len(albumIDs)+len(artistNames))
	keys := make([]string, 0, len(albumIDs)+len(artistNames))
	var items map[string]Artwork
	err := s.read(ctx, func(tx *sql.Tx) error {
		var err error
		albums, artists, err = artworkSubjects(ctx, tx, albumIDs, artistNames)
		if err != nil {
			return err
		}
		for _, subjects := range []map[string]ArtworkSubject{albums, artists} {
			for _, subject := range subjects {
				earlier, exists := unique[subject.Key]
				if !exists {
					keys = append(keys, subject.Key)
				}
				if !exists || !earlier.Eligible {
					unique[subject.Key] = subject
				}
			}
		}
		if len(keys) > 0 {
			items, err = readArtwork(ctx, tx, keys)
		}
		return err
	})
	if err != nil {
		return batch, err
	}
	// Save dormant references even when online artwork is off so listeners
	// can still upload their own images. Enable their lookup on a later visit.
	var due *int64
	if queue {
		due = &now
	}
	var subjects []ArtworkSubject
	for key, subject := range unique {
		item, exists := items[key]
		dormant := queue && item.Mode == "auto" && item.PinnedMBID == "" && item.State == "missing" && item.NextAttempt == nil
		visible := queue && item.Mode == "auto" && !item.HasImage && item.Priority < visibleArtworkPriority &&
			(item.State == "pending" || item.State == "retrying")
		if !exists || subject.Eligible && (!item.Eligible || dormant || visible) {
			if queue {
				subject.Priority = visibleArtworkPriority
			}
			subjects = append(subjects, subject)
		}
	}
	if len(subjects) > 0 {
		var updated map[string]Artwork
		batch.QueueError = s.write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO artwork (key, kind, name, credits_json, source_mbid, eligible, state, next_attempt, priority)
				SELECT value->>'Key', value->>'Kind', value->>'Name', value->'Credits', value->>'MBID', value->>'Eligible',
					CASE WHEN value->>'Eligible' AND ?1 IS NOT NULL THEN 'pending' ELSE 'missing' END,
					CASE WHEN value->>'Eligible' THEN ?1 END, value->>'Priority'
				FROM json_each(?2) WHERE true
				ON CONFLICT(key) DO UPDATE SET eligible = 1, credits_json = excluded.credits_json,
					priority = max(artwork.priority, excluded.priority),
					state = CASE WHEN mode = 'auto' AND pinned_mbid = '' AND artwork.state = 'missing' THEN excluded.state ELSE state END,
					next_attempt = CASE WHEN mode = 'auto' AND pinned_mbid = '' AND artwork.state = 'missing' THEN excluded.next_attempt ELSE next_attempt END
				WHERE excluded.eligible = 1 AND (artwork.eligible = 0 OR (?1 IS NOT NULL AND artwork.mode = 'auto'
					AND ((artwork.pinned_mbid = '' AND artwork.state = 'missing' AND artwork.next_attempt IS NULL)
					OR (artwork.state IN ('pending', 'retrying') AND artwork.priority < excluded.priority))))`, due, string(jsonTuple(subjects)))
			if err != nil {
				return err
			}
			updated, err = readArtwork(ctx, tx, keys)
			return err
		})
		if batch.QueueError == nil {
			items = updated
		}
	}
	for id, subject := range albums {
		if item, ok := items[subject.Key]; ok {
			batch.Albums[id] = item
		}
	}
	for name, subject := range artists {
		if item, ok := items[subject.Key]; ok {
			batch.Artists[name] = item
		}
	}
	return batch, nil
}

func artworkSubjects(ctx context.Context, tx *sql.Tx, albumIDs, artistNames []string) (map[string]ArtworkSubject, map[string]ArtworkSubject, error) {
	albums := make(map[string]ArtworkSubject, len(albumIDs))
	artists := make(map[string]ArtworkSubject, len(artistNames))
	coverage, err := readCoverage(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	bounds, ok := coverage.restrict(nil)
	if !ok {
		return albums, artists, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT listens.id, album, album_artists_json, release_mbid, artists_json
		FROM json_each(?) AS requested CROSS JOIN listens ON listens.id = requested.value
		WHERE album IS NOT NULL AND played_at_epoch >= ? AND played_at_epoch < ?`,
		string(jsonTuple(albumIDs)), bounds.Start, bounds.End)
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
		if len(credits) == 0 {
			// Imported histories often only have track credits. The provider
			// still validates the exact title and release credits before use.
			if err := json.Unmarshal([]byte(trackArtists), &credits); err != nil {
				return nil, nil, err
			}
		}
		albums[id] = artworkSubject("album", title, credits, releaseID, len(credits) != 0 || releaseID != "")
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT DISTINCT value FROM json_each(?) AS names
		WHERE EXISTS (
			SELECT 1 FROM listen_artists AS credit
			WHERE credit.artist = names.value AND artist_played_at >= ? AND artist_played_at < ?
		)`, string(jsonTuple(artistNames)), bounds.Start, bounds.End)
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
		SELECT key, mode, state, credit, license, license_url, source_url, pinned_mbid, revision, priority, image IS NOT NULL, eligible, next_attempt
		FROM artwork WHERE key IN (SELECT value FROM json_each(?))`, string(jsonTuple(keys)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[string]Artwork, len(keys))
	for rows.Next() {
		var item Artwork
		if err := rows.Scan(&item.Key, &item.Mode, &item.State, &item.Credit, &item.License, &item.LicenseURL, &item.SourceURL,
			&item.PinnedMBID, &item.Revision, &item.Priority, &item.HasImage, &item.Eligible, &item.NextAttempt); err != nil {
			return nil, err
		}
		items[item.Key] = item
	}
	return items, rows.Err()
}

type ArtworkSelection int

const (
	ArtworkIdentifiedAlbums ArtworkSelection = 1 << iota
	ArtworkUnidentifiedAlbums
	ArtworkArtists
	ArtworkAll = ArtworkIdentifiedAlbums | ArtworkUnidentifiedAlbums | ArtworkArtists
)

// Keep the values in step with ArtworkSelection. A set of bits selects multiple groups.
const artworkSelectionSQL = `(? = ? OR (? & CASE
	WHEN kind = 'artist' THEN 4
	WHEN pinned_mbid <> '' OR source_mbid <> '' OR resolved_mbid <> '' THEN 1
	ELSE 2 END) <> 0)`

func (s *Store) ArtworkDue(ctx context.Context, selection ArtworkSelection) (*int64, error) {
	var due *int64
	err := s.db.QueryRowContext(ctx, `
		SELECT (SELECT next_attempt FROM artwork WHERE mode = 'auto' AND image IS NULL AND next_attempt IS NOT NULL
			AND `+artworkSelectionSQL+` ORDER BY next_attempt, key LIMIT 1)`, selection, ArtworkAll, selection).Scan(&due)
	return due, err
}

type ArtworkJob struct {
	ArtworkSubject
	MatchedReleaseID string
	Failures         int
	Revision         int64
}

func (s *Store) NextArtwork(ctx context.Context, now int64, selection ArtworkSelection) (*ArtworkJob, error) {
	jobs, err := s.ArtworkJobs(ctx, now, selection, 1)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	return &jobs[0], nil
}

func (s *Store) ArtworkJobs(ctx context.Context, now int64, selection ArtworkSelection, limit int) ([]ArtworkJob, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT key, kind, name, credits_json,
			coalesce(nullif(pinned_mbid, ''), source_mbid), resolved_mbid, failures, revision
		FROM artwork WHERE mode = 'auto' AND image IS NULL AND next_attempt <= ? AND `+artworkSelectionSQL+`
		ORDER BY priority DESC, next_attempt, key LIMIT ?`, now, selection, ArtworkAll, selection, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]ArtworkJob, 0, limit)
	for rows.Next() {
		var job ArtworkJob
		var credits string
		if err := rows.Scan(&job.Key, &job.Kind, &job.Name, &credits, &job.MBID, &job.MatchedReleaseID, &job.Failures, &job.Revision); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(credits), &job.Credits); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// DeferArtwork keeps a partially checked job eligible for the remaining provider lookup.
func (s *Store) DeferArtwork(ctx context.Context, job ArtworkJob, until int64, matchedReleaseID string) error {
	return s.exec(ctx, `UPDATE artwork SET next_attempt = max(next_attempt, ?),
		resolved_mbid = coalesce(nullif(?, ''), resolved_mbid)
		WHERE key = ? AND revision = ? AND mode = 'auto' AND image IS NULL`, until, matchedReleaseID, job.Key, job.Revision)
}

type ArtworkResult struct {
	MBID, MIME, Credit, License, LicenseURL, SourceURL string
	Image                                              []byte
}

func (s *Store) FinishArtwork(ctx context.Context, job ArtworkJob, result ArtworkResult, state string, next *int64, failures int) error {
	return s.writeWithArtwork(ctx, int64(len(result.Image)), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE artwork SET resolved_mbid = ?, mime = ?, credit = ?, license = ?, license_url = ?, source_url = ?,
				image = ?, state = ?, next_attempt = ?, failures = ?, revision = revision + 1
			WHERE key = ? AND revision = ? AND mode = 'auto' AND image IS NULL`,
			result.MBID, result.MIME, result.Credit, result.License, result.LicenseURL, result.SourceURL,
			result.Image, state, next, failures, job.Key, job.Revision)
		return err
	})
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
