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
	Key, Kind, Name                 string
	Credits                         []string
	MBID                            string
	ResolvedMBID, WikidataID        string `json:"-"`
	ReleaseGroupID, ReleaseArtistID string `json:"-"`
	TrackTitle, TrackArtist         string `json:"-"`
	Eligible                        bool
	Priority                        int64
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
		dormant := queue && item.Mode == "auto" && item.State == "missing" && item.NextAttempt == nil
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
					state = CASE WHEN mode = 'auto' AND artwork.state = 'missing' THEN excluded.state ELSE state END,
					next_attempt = CASE WHEN mode = 'auto' AND artwork.state = 'missing' THEN excluded.next_attempt ELSE next_attempt END
				WHERE excluded.eligible = 1 AND (artwork.eligible = 0 OR (?1 IS NOT NULL AND artwork.mode = 'auto'
					AND ((artwork.state = 'missing' AND artwork.next_attempt IS NULL)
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

const artworkDue = "mode = 'auto' AND next_attempt IS NOT NULL AND (image IS NULL OR kind = 'artist')"

func (s *Store) ArtworkDue(ctx context.Context) (*int64, error) {
	var due *int64
	err := s.db.QueryRowContext(ctx, `
		SELECT (SELECT next_attempt FROM artwork WHERE `+artworkDue+` ORDER BY next_attempt, key LIMIT 1)`).Scan(&due)
	return due, err
}

type ArtworkJob struct {
	ArtworkSubject
	Failures   int
	Revision   int64
	ImageBytes int64
	pin        string
}

func (s *Store) NextArtwork(ctx context.Context, now int64) (*ArtworkJob, error) {
	for {
		job, err := s.dueArtworkJob(ctx, now)
		if err != nil || job == nil {
			return nil, err
		}
		// A discovery batch or browser lookup can have taken its snapshot
		// before an edit. Also guard jobs left over from an earlier version.
		live, err := exactArtworkReference(ctx, s.db, job.ArtworkSubject)
		if err != nil {
			return nil, err
		}
		if !live {
			err = s.write(ctx, func(tx *sql.Tx) error {
				var err error
				live, err = retainArtwork(ctx, tx, job.ArtworkSubject)
				return err
			})
			if err != nil {
				return nil, err
			}
			if !live {
				continue
			}
		}
		if job.pin != "" {
			job.MBID = job.pin
		}
		return job, nil
	}
}

func (s *Store) dueArtworkJob(ctx context.Context, now int64) (*ArtworkJob, error) {
	var job ArtworkJob
	var credits string
	err := s.db.QueryRowContext(ctx, `
		SELECT key, kind, name, credits_json, source_mbid, pinned_mbid,
			resolved_mbid, wikidata_id, release_group_id, release_artist_id, failures, revision, coalesce(length(image), 0)
		FROM artwork WHERE `+artworkDue+` AND next_attempt <= ?
		ORDER BY priority DESC, next_attempt, key LIMIT 1`, now).
		Scan(&job.Key, &job.Kind, &job.Name, &credits, &job.MBID, &job.pin, &job.ResolvedMBID, &job.WikidataID,
			&job.ReleaseGroupID, &job.ReleaseArtistID, &job.Failures, &job.Revision, &job.ImageBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(credits), &job.Credits); err != nil {
		return nil, err
	}
	return &job, nil
}

// ArtworkTrack uses the same covered album identity as the queue. Prefer a
// track credited to the album artist, and leave compound track credits alone.
func (s *Store) ArtworkTrack(ctx context.Context, subject ArtworkSubject) (title, artist string, err error) {
	if len(subject.Credits) != 1 {
		return "", "", nil
	}
	err = s.db.QueryRowContext(ctx, `
		SELECT title, json_extract(artists_json, '$[0]')
		FROM covered_listens
		WHERE album = ?1 AND release_mbid = '' AND `+albumCreditsSQL+` = ?2
			AND json_array_length(artists_json) = 1 AND title <> ''
		ORDER BY (artists_json = ?2) DESC, played_at_epoch DESC, id DESC LIMIT 1`, subject.Name, string(jsonTuple(subject.Credits))).Scan(&title, &artist)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

type ArtworkResult struct {
	MBID, WikidataID, ReleaseGroupID, ReleaseArtistID string
	MIME, Credit, License, LicenseURL, SourceURL      string
	Image                                             []byte
}

func (s *Store) FinishArtwork(ctx context.Context, job ArtworkJob, result ArtworkResult, state string, next *int64, failures int, providerIssue string) error {
	// The guarded revision also identifies the old blob credited to this replacement.
	growth := max(0, int64(len(result.Image))-job.ImageBytes)
	return s.writeWithArtwork(ctx, growth, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE artwork SET resolved_mbid = coalesce(nullif(?1, ''), resolved_mbid),
				wikidata_id = coalesce(nullif(?2, ''), wikidata_id),
				release_group_id = coalesce(nullif(?3, ''), release_group_id),
				release_artist_id = CASE WHEN ?3 <> '' THEN ?4 ELSE release_artist_id END,
				mime = CASE WHEN ?5 IS NOT NULL THEN ?6 ELSE mime END,
				credit = CASE WHEN ?5 IS NOT NULL THEN ?7 ELSE credit END,
				license = CASE WHEN ?5 IS NOT NULL THEN ?8 ELSE license END,
				license_url = CASE WHEN ?5 IS NOT NULL THEN ?9 ELSE license_url END,
				source_url = CASE WHEN ?5 IS NOT NULL THEN ?10 ELSE source_url END,
				image = coalesce(?5, image), state = CASE WHEN image IS NOT NULL THEN 'ready' ELSE ?11 END,
				next_attempt = ?12, failures = ?13, provider_issue = ?14,
				revision = revision + (image IS NULL OR ?5 IS NOT NULL)
			WHERE key = ?15 AND revision = ?16 AND mode = 'auto' AND (image IS NULL OR kind = 'artist')`,
			result.MBID, result.WikidataID, result.ReleaseGroupID, result.ReleaseArtistID,
			result.Image, result.MIME, result.Credit, result.License, result.LicenseURL, result.SourceURL,
			state, next, failures, providerIssue, job.Key, job.Revision)
		return err
	})
}

func (s *Store) OverrideArtwork(ctx context.Context, key, mode, pin, mime string, image []byte, now int64) (bool, error) {
	var updated string
	err := s.write(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			UPDATE artwork SET mode = ?1, pinned_mbid = ?2, mime = ?3, image = ?4, resolved_mbid = '',
				credit = '', license = '', license_url = '', source_url = '', failures = 0, revision = revision + 1,
				wikidata_id = '', release_group_id = '', release_artist_id = '', provider_issue = '',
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
