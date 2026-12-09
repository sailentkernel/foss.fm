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
func (s *Store) QueueLibraryArtwork(ctx context.Context, scanID, now int64) error {
	var subjects []ArtworkSubject
	err := s.read(ctx, func(tx *sql.Tx) error {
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
				SELECT album, `+albumCreditsSQL+` AS credits, release_mbid, artists_json, plays
				FROM `+source+` WHERE first_at >= ? AND first_at < ?
			)
			SELECT 'album', album, credits, release_mbid, sum(plays) FROM selected
			WHERE album IS NOT NULL GROUP BY album, credits, release_mbid
			UNION ALL
			SELECT 'artist', credit.value, '[]', '', sum(plays) FROM (SELECT artists_json, sum(plays) AS plays FROM selected GROUP BY artists_json)
			CROSS JOIN json_each(artists_json) AS credit WHERE credit.type = 'text'
			GROUP BY credit.value`, bounds.Start, bounds.End)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := make(map[string]int)
		for rows.Next() {
			var kind, name, encoded, release string
			var plays int64
			if err := rows.Scan(&kind, &name, &encoded, &release, &plays); err != nil {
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
			if index, exists := seen[subject.Key]; exists {
				subjects[index].Priority += plays
			} else {
				seen[subject.Key] = len(subjects)
				subject.Priority = plays
				subjects = append(subjects, subject)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	// Release the history snapshot and yield the write lock between batches
	// so a large scan can coexist with visible artwork and history edits.
	for batch := range slices.Chunk(subjects, 256) {
		if err := s.exec(ctx, `
				INSERT INTO artwork (key, kind, name, credits_json, source_mbid, eligible, state, next_attempt, scan_id, priority)
				SELECT value->>'Key', value->>'Kind', value->>'Name', value->'Credits', value->>'MBID', 1, 'pending', ?, ?, value->>'Priority'
				FROM json_each(?) WHERE true
				ON CONFLICT (key) DO UPDATE SET eligible = 1, scan_id = excluded.scan_id,
					priority = max(artwork.priority, excluded.priority),
					credits_json = CASE WHEN artwork.state = 'missing' AND artwork.scan_id <> excluded.scan_id THEN excluded.credits_json ELSE artwork.credits_json END,
					state = CASE WHEN artwork.state = 'missing' AND artwork.scan_id <> excluded.scan_id THEN 'pending' ELSE artwork.state END,
					next_attempt = CASE WHEN artwork.state = 'missing' AND artwork.scan_id <> excluded.scan_id THEN excluded.next_attempt ELSE artwork.next_attempt END
				WHERE artwork.mode = 'auto' AND artwork.image IS NULL
					AND (artwork.scan_id <> excluded.scan_id OR (artwork.state IN ('pending', 'retrying') AND artwork.priority < excluded.priority))`,
			now, scanID, string(jsonTuple(batch))); err != nil {
			return err
		}
	}
	return nil
}

type ArtworkProgress struct {
	Total     int64  `json:"total"`
	Ready     int64  `json:"ready"`
	Missing   int64  `json:"missing"`
	Pending   int64  `json:"pending"`
	Retrying  int64  `json:"retrying"`
	Skipped   int64  `json:"skipped"`
	WaitingOn string `json:"-"`
}

func (s *Store) ArtworkProgress(ctx context.Context, scanID int64) (result ArtworkProgress, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT count(*), count(*) FILTER (WHERE state = 'ready'),
			count(*) FILTER (WHERE mode = 'auto' AND state = 'missing'),
			count(*) FILTER (WHERE mode = 'auto' AND state = 'pending'),
			count(*) FILTER (WHERE mode = 'auto' AND state = 'retrying'),
			count(*) FILTER (WHERE mode = 'hidden'),
			coalesce(min(nullif(provider_issue, '')) FILTER (WHERE state = 'retrying'), '')
		FROM artwork WHERE scan_id > 0 AND scan_id = ?`, scanID).
		Scan(&result.Total, &result.Ready, &result.Missing, &result.Pending, &result.Retrying, &result.Skipped, &result.WaitingOn)
	return
}
