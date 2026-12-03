package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

type CollectionPage struct {
	Tracks [][]any
	Plays  [][]any
	Next   *Position
}

type collectionTrack struct {
	title, artists, albumArtists, release string
	album                                 sql.NullString
}

// ListCollection sends track metadata once per batch. ListListens remains the
// small, cursor-based endpoint for history tables.
func (s *Store) ListCollection(ctx context.Context, query ListenQuery, referencesOnly bool) (page CollectionPage, err error) {
	limit := 12_000
	if referencesOnly {
		limit = 24_000
	}
	page.Tracks = make([][]any, 0)
	page.Plays = make([][]any, 0)
	err = s.read(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		bounds, ok := coverage.restrict(query.Bounds)
		if !ok {
			return nil
		}
		filter, args := listenFilter(query, bounds, true)
		rows, err := tx.QueryContext(ctx, "SELECT "+listenColumns+filter+
			" ORDER BY played_at_epoch DESC, id DESC LIMIT ?", append(args, limit+1)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		tracks := make(map[collectionTrack]int)
		var last Position
		for rows.Next() {
			if len(page.Plays) == limit {
				page.Next = &last
				break
			}
			var pos Position
			var track collectionTrack
			var played, length *int64
			if err := rows.Scan(&pos.ID, &pos.PlayedAtUnix, &track.title, &track.artists, &track.album, &played,
				&track.albumArtists, &track.release, &length); err != nil {
				return err
			}
			index, exists := tracks[track]
			if !exists {
				index = len(page.Tracks)
				tracks[track] = index
				var album *string
				if track.album.Valid {
					album = &track.album.String
				}
				metadata := []any{track.title, json.RawMessage(track.artists), album,
					json.RawMessage(track.albumArtists), track.release}
				if referencesOnly {
					metadata = append(metadata, pos.ID)
				}
				page.Tracks = append(page.Tracks, metadata)
			}
			var id any
			if !referencesOnly {
				id = pos.ID
			}
			page.Plays = append(page.Plays, []any{id, pos.PlayedAtUnix, index, played, length})
			last = pos
		}
		return rows.Err()
	})
	return
}
