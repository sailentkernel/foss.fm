package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math/big"
	"strconv"
)

type Totals struct {
	Plays, UniqueTracks, UniqueArtists                            int64
	KnownDurationSeconds, PlaysWithDuration, PlaysWithoutDuration int64
	EstimatedDurationSeconds, PlaysWithEstimatedDuration          int64
}

type Overview struct {
	Coverage Coverage
	Totals   Totals
}

func totals(ctx context.Context, tx *sql.Tx, bounds Bounds) (Totals, error) {
	var result Totals
	err := tx.QueryRowContext(ctx, `
		WITH selected AS (
			SELECT title, artists_json, duration_seconds, track_length_seconds, duration_played_ms, track_length_ms,
				(duration_played_ms IS NOT NULL OR duration_seconds IS NOT NULL) AS measured
			FROM listens
			WHERE played_at_epoch >= ? AND played_at_epoch < ?
		)
		SELECT count(*),
			(SELECT count(*) FROM (SELECT DISTINCT title, artists_json FROM selected)),
			(SELECT count(DISTINCT credit.value)
				FROM (SELECT DISTINCT artists_json FROM selected) CROSS JOIN json_each(artists_json) AS credit),
			coalesce(viewer_duration_sum(duration_seconds, duration_played_ms), 0),
			count(*) FILTER (WHERE measured), count(*) FILTER (WHERE NOT measured),
			coalesce(viewer_duration_sum(track_length_seconds, track_length_ms) FILTER (WHERE NOT measured), 0),
			count(coalesce(track_length_ms, track_length_seconds)) FILTER (WHERE NOT measured)
		FROM selected`, bounds.Start, bounds.End).Scan(
		&result.Plays, &result.UniqueTracks, &result.UniqueArtists, &result.KnownDurationSeconds,
		&result.PlaysWithDuration, &result.PlaysWithoutDuration, &result.EstimatedDurationSeconds, &result.PlaysWithEstimatedDuration)
	return result, err
}

func (s *Store) ReadOverview(ctx context.Context, bounds Bounds) (result Overview, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		var err error
		if result.Coverage, err = readCoverage(ctx, tx); err != nil {
			return err
		}
		covered, _ := result.Coverage.restrict(&bounds)
		result.Totals, err = totals(ctx, tx, covered)
		return err
	})
	return
}

type RankedArtist struct {
	Artist string
	Plays  int64
}

type RankedTrack struct {
	Title   string
	Artists []string
	Plays   int64
}

type Rankings struct {
	Coverage Coverage
	Artists  []RankedArtist
	Tracks   []RankedTrack
	Albums   []RankedAlbum
}

type RankedAlbum struct {
	ListenID    string
	Title       string
	Artists     []string
	ReleaseMBID string
	Plays       int64
}

func (s *Store) ReadRankings(ctx context.Context, bounds Bounds, limit int) (result Rankings, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		var err error
		if result.Coverage, err = readCoverage(ctx, tx); err != nil {
			return err
		}
		bounds, _ := result.Coverage.restrict(&bounds)
		if result.Artists, err = rankedArtists(ctx, tx, bounds, limit); err != nil {
			return err
		}
		if result.Tracks, err = rankedTracks(ctx, tx, bounds, limit); err != nil {
			return err
		}
		result.Albums, err = rankedAlbums(ctx, tx, bounds, limit)
		return err
	})
	return
}

func rankedAlbums(ctx context.Context, tx *sql.Tx, bounds Bounds, limit int) ([]RankedAlbum, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH ranked AS (
			SELECT `+albumIdentitySQL+` AS album_key, min(id) AS listen_id, count(*) AS plays
			FROM listens
			WHERE album IS NOT NULL AND played_at_epoch >= ? AND played_at_epoch < ?
			GROUP BY album_key
			ORDER BY plays DESC, album_key COLLATE BINARY LIMIT ?
		)
		SELECT id, album, `+albumCreditsSQL+`, release_mbid, ranked.plays
		FROM ranked JOIN listens ON id = ranked.listen_id
		ORDER BY ranked.plays DESC, ranked.album_key COLLATE BINARY`, bounds.Start, bounds.End, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RankedAlbum, 0, limit)
	for rows.Next() {
		var entry RankedAlbum
		var credits string
		if err := rows.Scan(&entry.ListenID, &entry.Title, &credits, &entry.ReleaseMBID, &entry.Plays); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(credits), &entry.Artists); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func rankedArtists(ctx context.Context, tx *sql.Tx, bounds Bounds, limit int) ([]RankedArtist, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH credits AS (
			SELECT artists_json, count(*) AS plays FROM listens
			WHERE played_at_epoch >= ? AND played_at_epoch < ? GROUP BY artists_json
		)
		SELECT credit.value AS artist, sum(plays) AS plays FROM credits CROSS JOIN json_each(artists_json) AS credit
		WHERE credit.type = 'text' GROUP BY artist ORDER BY plays DESC, artist COLLATE BINARY LIMIT ?`, bounds.Start, bounds.End, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RankedArtist, 0, limit)
	for rows.Next() {
		var entry RankedArtist
		if err := rows.Scan(&entry.Artist, &entry.Plays); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func rankedTracks(ctx context.Context, tx *sql.Tx, bounds Bounds, limit int) ([]RankedTrack, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT title, artists_json, count(*) AS plays FROM listens
		WHERE played_at_epoch >= ? AND played_at_epoch < ?
		GROUP BY title, artists_json
		ORDER BY plays DESC, title COLLATE BINARY, artists_json COLLATE viewer_artist_order LIMIT ?`,
		bounds.Start, bounds.End, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RankedTrack, 0, limit)
	for rows.Next() {
		var entry RankedTrack
		var artists string
		if err := rows.Scan(&entry.Title, &artists, &entry.Plays); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(artists), &entry.Artists); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

type DayBounds struct {
	Date      string
	Intervals []Bounds
}

type ActivityDay struct {
	Date       string
	Plays      *int64
	ScanStatus string
}

type Activity struct {
	Coverage Coverage
	Days     []ActivityDay
}

func (s *Store) ReadActivity(ctx context.Context, dates []DayBounds) (result Activity, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		var err error
		if result.Coverage, err = readCoverage(ctx, tx); err != nil {
			return err
		}
		counts, err := activityCounts(ctx, tx, dates, result.Coverage)
		if err != nil {
			return err
		}
		result.Days = make([]ActivityDay, 0, len(dates))
		for _, date := range dates {
			day := ActivityDay{Date: date.Date, ScanStatus: dayScanStatus(date, result.Coverage)}
			if day.ScanStatus != "unscanned" {
				count := counts[date.Date]
				day.Plays = &count
			}
			result.Days = append(result.Days, day)
		}
		return nil
	})
	return
}

func dayScanStatus(day DayBounds, coverage Coverage) string {
	full, intersects := true, false
	for _, span := range day.Intervals {
		if coverage.Includes(span.Start, span.End) {
			intersects = true
		} else {
			full = false
			intersects = intersects || (coverage.From != nil && span.Start < span.End &&
				span.Start < *coverage.To && span.End > *coverage.From)
		}
	}
	switch {
	case full:
		return "scanned"
	case intersects:
		return "partial"
	default:
		return "unscanned"
	}
}

// Read across all requested intervals, including the part of a date that
// repeats after the next date's first midnight. Grouping excludes other dates.
func activityBounds(dates []DayBounds) Bounds {
	bounds := dates[0].Intervals[0]
	for _, day := range dates {
		for _, span := range day.Intervals {
			bounds.Start = min(bounds.Start, span.Start)
			bounds.End = max(bounds.End, span.End)
		}
	}
	return bounds
}

func activityCounts(ctx context.Context, tx *sql.Tx, dates []DayBounds, coverage Coverage) (map[string]int64, error) {
	intervals := make([][]any, 0, len(dates))
	for _, day := range dates {
		for _, span := range day.Intervals {
			if covered, ok := coverage.restrict(&span); ok {
				intervals = append(intervals, []any{day.Date, covered.Start, covered.End})
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT value->>0 AS day, sum((
			SELECT count(*) FROM listens WHERE played_at_epoch >= value->>1 AND played_at_epoch < value->>2
		))
		FROM json_each(?) GROUP BY day`, string(jsonTuple(intervals)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]int64, len(dates))
	for rows.Next() {
		var day string
		var count int64
		if err := rows.Scan(&day, &count); err != nil {
			return nil, err
		}
		result[day] = count
	}
	return result, rows.Err()
}

type Comparison struct {
	Current, Previous Totals
	Coverage          Coverage
	Delta             *int64
	DeltaPct          *float64
}

func (s *Store) ReadComparison(ctx context.Context, current, previous Bounds) (result Comparison, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		var err error
		if result.Coverage, err = readCoverage(ctx, tx); err != nil {
			return err
		}
		currentCovered, _ := result.Coverage.restrict(&current)
		previousCovered, _ := result.Coverage.restrict(&previous)
		if result.Current, err = totals(ctx, tx, currentCovered); err != nil {
			return err
		}
		if result.Previous, err = totals(ctx, tx, previousCovered); err != nil {
			return err
		}
		if result.Coverage.Includes(previous.Start, current.End) {
			delta := result.Current.Plays - result.Previous.Plays
			result.Delta = &delta
			if result.Previous.Plays > 0 {
				// Round rationally so decimal half ties do not depend on float precision.
				pct := new(big.Rat).SetFrac64(delta, result.Previous.Plays)
				pct.Mul(pct, big.NewRat(100, 1))
				value, _ := strconv.ParseFloat(pct.FloatString(2), 64)
				result.DeltaPct = &value
			}
		}
		return nil
	})
	return
}
