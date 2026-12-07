package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
)

type BreakdownArtist struct {
	Name  string        `json:"name"`
	Plays int64         `json:"plays"`
	Songs []ArtistTrack `json:"songs,omitempty"`
}

type Breakdown struct {
	Plays     int64             `json:"plays"`
	Seconds   int64             `json:"seconds"`
	Known     int64             `json:"known"`
	Estimated int64             `json:"estimated"`
	Artists   []BreakdownArtist `json:"artists"`
	Album     *AlbumSummary     `json:"-"`
	Recent    []Listen          `json:"-"`
}

func excludedCreditsSQL(credits string) string {
	return " AND NOT EXISTS (SELECT 1 FROM json_each(" + credits + ") AS credit WHERE credit.value IN (SELECT value FROM json_each(?)))"
}

func (s *Store) ReadBreakdown(ctx context.Context, bounds Bounds, day *DayBounds, excluded []string) (result Breakdown, err error) {
	result.Artists = []BreakdownArtist{}
	err = s.read(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		selected, ok := coverage.restrict(&bounds)
		if !ok && day == nil {
			return nil
		}
		source, args := " FROM listen_rollup_events WHERE first_at >= ? AND first_at < ?", []any{selected.Start, selected.End}
		group := "artists_json"
		var intervals string
		if day != nil {
			intervals = activityIntervals([]DayBounds{*day}, coverage)
			source = `
				FROM json_each(?) AS span CROSS JOIN listen_rollup_events
				WHERE first_at >= span.value->>1 AND first_at < span.value->>2`
			args = []any{intervals}
			group = "title, artists_json"
		}
		if len(excluded) != 0 {
			source += excludedCreditsSQL("artists_json")
			args = append(args, string(jsonTuple(excluded)))
		}
		title := "''"
		if day != nil {
			title = "title"
		}
		rows, err := tx.QueryContext(ctx, "SELECT "+title+`, artists_json,
			count(*), sum(known), sum(estimated), viewer_duration_sum(seconds, NULL)
			`+source+" GROUP BY "+group+" ORDER BY count(*) DESC, "+title+" COLLATE BINARY, artists_json COLLATE BINARY", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		byName := make(map[string]*BreakdownArtist)
		for rows.Next() {
			var track ArtistTrack
			var credits string
			var known, estimated, seconds int64
			if err := rows.Scan(&track.Title, &credits, &track.Plays, &known, &estimated, &seconds); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(credits), &track.Artists); err != nil {
				return err
			}
			result.Plays += track.Plays
			result.Known += known
			result.Estimated += estimated
			result.Seconds += min(seconds, math.MaxInt64-result.Seconds)
			for _, name := range track.Artists {
				artist := byName[name]
				if artist == nil {
					artist = &BreakdownArtist{Name: name}
					byName[name] = artist
				}
				artist.Plays += track.Plays
				if day != nil {
					artist.Songs = append(artist.Songs, track)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, artist := range byName {
			result.Artists = append(result.Artists, *artist)
		}
		slices.SortFunc(result.Artists, func(a, b BreakdownArtist) int {
			if order := cmp.Compare(b.Plays, a.Plays); order != 0 {
				return order
			}
			return cmp.Compare(a.Name, b.Name)
		})
		if day == nil || result.Plays == 0 {
			return nil
		}
		days := []ActivityDay{{Date: day.Date}}
		if err := activityAlbums(ctx, tx, intervals, days, map[string]int{day.Date: 0}); err != nil {
			return err
		}
		result.Album = days[0].Album
		recent, err := tx.QueryContext(ctx, "SELECT "+listenColumns+intervalListensSQL+
			" ORDER BY played_at_epoch DESC, id DESC LIMIT 8", intervals)
		if err != nil {
			return err
		}
		defer recent.Close()
		for recent.Next() {
			listen, err := scanListen(recent)
			if err != nil {
				return err
			}
			result.Recent = append(result.Recent, listen)
		}
		return recent.Err()
	})
	return
}
