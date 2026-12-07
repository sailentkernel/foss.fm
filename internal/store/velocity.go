package store

import (
	"context"
	"database/sql"
)

type Velocity struct {
	Artists []string         `json:"artists"`
	Series  []VelocitySeries `json:"series"`
}

type VelocitySeries struct {
	Artist string  `json:"artist"`
	Values []int64 `json:"values"`
}

func (s *Store) ReadVelocity(ctx context.Context, days []DayBounds, selected []string) (result Velocity, err error) {
	result = Velocity{Artists: []string{}, Series: []VelocitySeries{}}
	if len(days) == 0 {
		return result, nil
	}
	err = s.read(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		intervals := activityIntervals(days, coverage)
		if selected == nil {
			choices, err := velocityArtists(ctx, tx, coverage, days, intervals)
			if err != nil {
				return err
			}
			result.Artists = choices
			selected = choices[:min(3, len(choices))]
		}
		series := make(map[string][]int64, len(selected))
		for _, artist := range selected {
			values := make([]int64, len(days))
			series[artist] = values
			result.Series = append(result.Series, VelocitySeries{Artist: artist, Values: values})
		}
		if len(selected) == 0 {
			return nil
		}

		indices := make(map[string]int, len(days))
		for i, day := range days {
			indices[day.Date] = i
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT names.value, span.value->>0 AS day, sum((
				SELECT count(*) FROM listen_artists
				WHERE artist = names.value AND artist_played_at >= span.value->>1 AND artist_played_at < span.value->>2
			))
			FROM json_each(?) AS names CROSS JOIN json_each(?) AS span GROUP BY names.value, day`,
			string(jsonTuple(selected)), intervals)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var artist, date string
			var count int64
			if err := rows.Scan(&artist, &date, &count); err != nil {
				return err
			}
			series[artist][indices[date]] = count
		}
		for _, line := range result.Series {
			for i := 1; i < len(line.Values); i++ {
				line.Values[i] += line.Values[i-1]
			}
		}
		return rows.Err()
	})
	return
}

func velocityArtists(ctx context.Context, tx *sql.Tx, coverage Coverage, days []DayBounds, intervals string) ([]string, error) {
	first, last := days[0], days[len(days)-1]
	from := intervalListensSQL
	args := []any{intervals}
	metric := "count(*)"
	if len(first.Intervals) == 1 && len(last.Intervals) == 1 {
		bounds := activityBounds(days)
		bounds, _ = coverage.restrict(&bounds)
		source, err := aggregateListens(ctx, tx, bounds)
		if err != nil {
			return nil, err
		}
		from = " FROM " + source + " WHERE first_at >= ? AND first_at < ?"
		args = []any{bounds.Start, bounds.End}
		metric = "sum(plays)"
	}
	rows, err := tx.QueryContext(ctx, `
		WITH credits AS (
			SELECT artists_json, `+metric+` AS plays `+from+` GROUP BY artists_json
		)
		SELECT credit.value AS artist FROM credits CROSS JOIN json_each(artists_json) AS credit
		WHERE credit.type = 'text' GROUP BY artist ORDER BY sum(plays) DESC, artist COLLATE BINARY`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	artists := []string{}
	for rows.Next() {
		var artist string
		if err := rows.Scan(&artist); err != nil {
			return nil, err
		}
		artists = append(artists, artist)
	}
	return artists, rows.Err()
}
