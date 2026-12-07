package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
)

// QueueLibraryArtwork discovers subjects from covered history, including ones
// that have never appeared in the browser. It only reopens automatic misses.
func (s *Store) QueueLibraryArtwork(ctx context.Context, now int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		bounds, covered := coverage.restrict(nil)
		if !covered {
			return nil
		}
		source, err := aggregateListens(ctx, tx, bounds)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			WITH selected AS NOT MATERIALIZED (
				SELECT album, `+albumCreditsSQL+` AS credits, release_mbid, artists_json
				FROM `+source+` WHERE first_at >= ? AND first_at < ?
			)
			SELECT 'album', album, credits, release_mbid FROM selected
			WHERE album IS NOT NULL GROUP BY album, credits, release_mbid
			UNION ALL
			SELECT 'artist', credit.value, '[]', '' FROM (SELECT DISTINCT artists_json FROM selected)
			CROSS JOIN json_each(artists_json) AS credit WHERE credit.type = 'text'
			GROUP BY credit.value`, bounds.Start, bounds.End)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := make(map[string]struct{})
		subjects := make([]ArtworkSubject, 0)
		for rows.Next() {
			var kind, name, encoded, release string
			if err := rows.Scan(&kind, &name, &encoded, &release); err != nil {
				return err
			}
			var credits []string
			if err := json.Unmarshal([]byte(encoded), &credits); err != nil {
				return err
			}
			if strings.TrimSpace(name) == "" || kind == "album" && len(credits) == 0 && !ValidMBID(release) {
				continue
			}
			subject := artworkSubject(kind, name, credits, release, true)
			if _, exists := seen[subject.Key]; !exists {
				seen[subject.Key] = struct{}{}
				subjects = append(subjects, subject)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for batch := range slices.Chunk(subjects, 256) {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO artwork (key, kind, name, credits_json, source_mbid, eligible, state, next_attempt)
				SELECT value->>'Key', value->>'Kind', value->>'Name', value->'Credits', value->>'MBID', 1, 'pending', ?
				FROM json_each(?) WHERE true
				ON CONFLICT (key) DO UPDATE SET eligible = 1, credits_json = excluded.credits_json,
					state = 'pending', next_attempt = excluded.next_attempt
				WHERE artwork.mode = 'auto' AND artwork.image IS NULL AND artwork.state = 'missing'`,
				now, string(jsonTuple(batch))); err != nil {
				return err
			}
		}
		return nil
	})
}
