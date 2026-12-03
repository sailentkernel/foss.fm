package store

import (
	"context"
	"database/sql"
)

type AlbumSummary struct {
	Key string
	RankedAlbum
}

type ProfileTrack struct {
	Listen
	Plays int64
}

type MusicProfile struct {
	FirstPlayed *int64
	Plays       int64
	Seconds     int64
	Known       int64
	Estimated   int64
	AlbumCount  int64
	Albums      []AlbumSummary
	Tracks      []ProfileTrack
	Recent      []Listen
	Latest      *Listen
}

func (s *Store) ReadMusicProfile(ctx context.Context, query ListenQuery, albumLimit, albumOffset int) (result MusicProfile, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		full, ok := coverage.restrict(nil)
		if !ok {
			return nil
		}
		selected, hasPlays := coverage.restrict(query.Bounds)
		if !hasPlays {
			selected = Bounds{}
		}
		filter, args := listenFilter(ListenQuery{Artist: query.Artist, Album: query.Album, Track: query.Track}, full, false)
		const inPeriod = "(played_at_epoch >= ? AND played_at_epoch < ?)"
		periodArgs := append([]any{selected.Start, selected.End}, args...)
		err = tx.QueryRowContext(ctx, `
			SELECT min(played_at_epoch), count(*) FILTER (WHERE selected),
				coalesce(viewer_duration_sum(seconds, NULL) FILTER (WHERE selected), 0),
				count(*) FILTER (WHERE selected AND measured),
				count(*) FILTER (WHERE selected AND NOT measured AND seconds IS NOT NULL)
			FROM (
				SELECT played_at_epoch, `+inPeriod+` AS selected,
					(duration_played_ms IS NOT NULL OR duration_seconds IS NOT NULL) AS measured,
					coalesce((duration_played_ms + 500) / 1000, duration_seconds,
						max(1, (track_length_ms + 500) / 1000), track_length_seconds) AS seconds
				`+filter+`
			)`, periodArgs...).Scan(&result.FirstPlayed, &result.Plays, &result.Seconds, &result.Known, &result.Estimated)
		if err != nil || result.FirstPlayed == nil {
			return err
		}

		if query.Album == nil || query.Track != nil {
			if err := profileAlbums(ctx, tx, &result, filter, periodArgs, albumLimit, albumOffset); err != nil {
				return err
			}
		}
		if query.Track == nil && result.Plays > 0 {
			if err := profileTracks(ctx, tx, &result, query, selected); err != nil {
				return err
			}
		}
		filter, args = listenFilter(query, full, true)
		if query.Artist == "" {
			row, err := scanListen(tx.QueryRowContext(ctx, "SELECT "+listenColumns+filter+
				" ORDER BY played_at_epoch DESC, id DESC LIMIT 1", args...))
			if err != nil {
				return err
			}
			result.Latest = &row
		}
		if result.Plays == 0 {
			return nil
		}
		filter, args = listenFilter(query, selected, true)
		rows, err := tx.QueryContext(ctx, "SELECT "+listenColumns+filter+
			" ORDER BY played_at_epoch DESC, id DESC LIMIT 5", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			row, err := scanListen(rows)
			if err != nil {
				return err
			}
			result.Recent = append(result.Recent, row)
		}
		return rows.Err()
	})
	return
}

func profileAlbums(ctx context.Context, tx *sql.Tx, result *MusicProfile, filter string, args []any, limit, offset int) error {
	rows, err := tx.QueryContext(ctx, `
		WITH grouped AS (
			SELECT `+albumIdentitySQL+` AS album_key, album, `+albumCreditsSQL+` AS credits, release_mbid, id,
				count(*) FILTER (WHERE played_at_epoch >= ? AND played_at_epoch < ?) AS plays,
				max(played_at_epoch) AS latest
			`+filter+` AND album IS NOT NULL
			GROUP BY album_key
		)
		SELECT album_key, album, credits, release_mbid, id, plays, count(*) OVER ()
		FROM grouped ORDER BY latest DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		entry, err := scanAlbumSummary(rows, &result.AlbumCount)
		if err != nil {
			return err
		}
		result.Albums = append(result.Albums, entry)
	}
	return rows.Err()
}

func profileTracks(ctx context.Context, tx *sql.Tx, result *MusicProfile, query ListenQuery, bounds Bounds) error {
	filter, args := listenFilter(query, bounds, false)
	rows, err := tx.QueryContext(ctx, `
		WITH ranked AS (
			SELECT id AS representative, count(*) AS plays, max(played_at_epoch) AS latest
			`+filter+`
			GROUP BY title, artists_json, CASE WHEN album IS NOT NULL THEN `+albumIdentitySQL+` END
			ORDER BY plays DESC, title COLLATE BINARY, latest DESC, representative DESC LIMIT 5
		)
		SELECT `+listenColumns+`, ranked.plays
		FROM ranked JOIN listens ON id = ranked.representative
		ORDER BY ranked.plays DESC, title COLLATE BINARY, ranked.latest DESC, id DESC`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var plays int64
		row, err := scanListen(rows, &plays)
		if err != nil {
			return err
		}
		result.Tracks = append(result.Tracks, ProfileTrack{row, plays})
	}
	return rows.Err()
}
