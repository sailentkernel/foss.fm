package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

const intervalListensSQL = `
	FROM (SELECT value->>0 AS local_day, value->>1 AS span_start, value->>2 AS span_end FROM json_each(?))
	CROSS JOIN listens WHERE played_at_epoch >= span_start AND played_at_epoch < span_end`

func activityAlbums(ctx context.Context, tx *sql.Tx, intervals string, days []ActivityDay, index map[string]int) error {
	rows, err := tx.QueryContext(ctx, `
		WITH grouped AS (
			SELECT local_day AS day, `+albumIdentitySQL+` AS album_key, count(*) AS plays,
				max(printf('%012d', played_at_epoch + 62135596800) || id) AS latest
			`+intervalListensSQL+` AND album IS NOT NULL GROUP BY day, album_key
		), finalists AS (
			SELECT *, max(plays) OVER (PARTITION BY day) AS peak FROM grouped
		), ranked AS (
			SELECT day, album_key, album, `+albumCreditsSQL+` AS credits, release_mbid, id, plays,
				row_number() OVER (PARTITION BY day ORDER BY plays DESC, album COLLATE BINARY,
					`+albumCreditsSQL+` COLLATE BINARY, album_key COLLATE BINARY) AS position
			FROM finalists CROSS JOIN listens ON id = substr(latest, 13)
			WHERE plays = peak
		)
		SELECT album_key, album, credits, release_mbid, id, plays, day FROM ranked WHERE position = 1`, intervals)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var date string
		album, err := scanAlbumSummary(rows, &date)
		if err != nil {
			return err
		}
		days[index[date]].Album = &album
	}
	return rows.Err()
}

type creditPlays struct {
	artists []string
	plays   int64
}

// Grouping by credit array preserves the exclusive chart segments: a play
// involving multiple top artists belongs to the highest-ranked one.
func activityArtists(ctx context.Context, tx *sql.Tx, intervals string, days []ActivityDay, index map[string]int) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT local_day AS day, artists_json, count(*)
		`+intervalListensSQL+` GROUP BY day, artists_json ORDER BY day`, intervals)
	if err != nil {
		return err
	}
	defer rows.Close()
	var current string
	var groups []creditPlays
	for rows.Next() {
		var day, encoded string
		var group creditPlays
		if err := rows.Scan(&day, &encoded, &group.plays); err != nil {
			return err
		}
		if current != "" && current != day {
			setArtistSegments(&days[index[current]], groups)
			groups = groups[:0]
		}
		current = day
		if err := json.Unmarshal([]byte(encoded), &group.artists); err != nil {
			return err
		}
		groups = append(groups, group)
	}
	if current != "" {
		setArtistSegments(&days[index[current]], groups)
	}
	return rows.Err()
}

func rankCredits(groups []creditPlays) []RankedArtist {
	counts := make(map[string]int64)
	for _, group := range groups {
		for _, name := range group.artists {
			counts[name] += group.plays
		}
	}
	ranked := make([]RankedArtist, 0, len(counts))
	for name, plays := range counts {
		ranked = append(ranked, RankedArtist{name, plays})
	}
	slices.SortFunc(ranked, func(a, b RankedArtist) int {
		if order := cmp.Compare(b.Plays, a.Plays); order != 0 {
			return order
		}
		return cmp.Compare(a.Artist, b.Artist)
	})
	return ranked
}

func setArtistSegments(day *ActivityDay, groups []creditPlays) {
	ranked := rankCredits(groups)
	for _, item := range ranked[:min(3, len(ranked))] {
		day.Artists = append(day.Artists, item.Artist)
	}
	day.Segments = make([]int64, len(day.Artists)+1)
	for _, group := range groups {
		position := len(day.Artists)
		for i, name := range day.Artists {
			if slices.Contains(group.artists, name) {
				position = i
				break
			}
		}
		day.Segments[position] += group.plays
	}
}
