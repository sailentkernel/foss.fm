package store

import (
	"context"
	"database/sql"
	"time"
)

type Velocity struct {
	Artists []string         `json:"artists"`
	Series  []VelocitySeries `json:"series"`
}

type VelocitySeries struct {
	Artist string  `json:"artist"`
	Values []int64 `json:"values"`
}

func (s *Store) ReadVelocity(ctx context.Context, days []DayBounds, zone *time.Location, selected []string) (result Velocity, err error) {
	result = Velocity{Artists: []string{}, Series: []VelocitySeries{}}
	bounds := activityBounds(days)
	err = s.read(ctx, func(tx *sql.Tx) error {
		if selected == nil {
			choices, err := velocityArtists(ctx, tx, bounds, days)
			if err != nil {
				return err
			}
			result.Artists = choices
			selected = choices[:min(3, len(choices))]
		}
		for _, artist := range selected {
			result.Series = append(result.Series, VelocitySeries{Artist: artist, Values: make([]int64, len(days))})
		}
		if len(selected) == 0 {
			return nil
		}

		indices := make(map[string]int, len(days))
		for i, day := range days {
			indices[day.Date] = i
		}
		series := make(map[string][]int64, len(selected))
		for _, line := range result.Series {
			series[line.Artist] = line.Values
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT artist, played_at_epoch, count(*) FROM covered_listens JOIN listen_artists ON listen_id = id
			WHERE played_at_epoch >= ? AND played_at_epoch < ? AND artist IN (SELECT value FROM json_each(?))
			GROUP BY artist, played_at_epoch`, bounds.Start, bounds.End, string(jsonTuple(selected)))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var artist string
			var epoch, count int64
			if err := rows.Scan(&artist, &epoch, &count); err != nil {
				return err
			}
			if i, ok := indices[time.Unix(epoch, 0).In(zone).Format(time.DateOnly)]; ok {
				series[artist][i] += count
			}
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

func velocityArtists(ctx context.Context, tx *sql.Tx, bounds Bounds, days []DayBounds) ([]string, error) {
	// Usually one continuous interval suffices. Use local date membership when the
	// timezone repeats a midnight at either end of the requested range.
	first, last := days[0], days[len(days)-1]
	condition := ""
	args := []any{bounds.Start, bounds.End}
	if len(first.Intervals) > 1 || len(last.Intervals) > 1 {
		var spans []Bounds
		for _, day := range days {
			spans = append(spans, day.Intervals...)
		}
		condition = `AND EXISTS (SELECT 1 FROM json_each(?) WHERE played_at_epoch >= json_extract(value, '$.Start')
			AND played_at_epoch < json_extract(value, '$.End'))`
		args = append(args, string(jsonTuple(spans)))
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT artist FROM covered_listens JOIN listen_artists ON listen_id = id
		WHERE played_at_epoch >= ? AND played_at_epoch < ? `+condition+`
		GROUP BY artist ORDER BY count(*) DESC, artist COLLATE BINARY`, args...)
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
