package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

type ArtistMapNode struct {
	Name  string `json:"name"`
	Plays int64  `json:"plays"`
}

type ArtistMapEdge struct {
	A     string `json:"a"`
	B     string `json:"b"`
	Plays int64  `json:"plays"`
}

type ArtistMap struct {
	Nodes  []ArtistMapNode `json:"nodes"`
	Edges  []ArtistMapEdge `json:"edges"`
	Latest *int64          `json:"-"`
}

func (s *Store) ReadArtistMap(ctx context.Context, requested Bounds, limit int) (result ArtistMap, err error) {
	result.Nodes, result.Edges = []ArtistMapNode{}, []ArtistMapEdge{}
	err = s.read(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		bounds, ok := coverage.restrict(&requested)
		if !ok {
			return nil
		}
		source, err := aggregateListens(ctx, tx, bounds)
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT max(played_at_epoch) FROM listens WHERE played_at_epoch >= ? AND played_at_epoch < ?",
			bounds.Start, bounds.End).Scan(&result.Latest); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT artists_json, sum(plays) FROM `+source+`
			WHERE first_at >= ? AND first_at < ? GROUP BY artists_json ORDER BY max(latest) DESC`, bounds.Start, bounds.End)
		if err != nil {
			return err
		}
		defer rows.Close()
		var groups []creditPlays
		for rows.Next() {
			var group creditPlays
			var credits string
			if err := rows.Scan(&credits, &group.plays); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(credits), &group.artists); err != nil {
				return err
			}
			groups = append(groups, group)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		ranked := rankCredits(groups)
		included := make(map[string]bool, limit)
		for _, artist := range ranked[:min(limit, len(ranked))] {
			included[artist.Artist] = true
			result.Nodes = append(result.Nodes, ArtistMapNode{artist.Artist, artist.Plays})
		}
		edges := map[[2]string]int{}
		for _, group := range groups {
			for i, a := range group.artists {
				if !included[a] {
					continue
				}
				for _, b := range group.artists[i+1:] {
					if !included[b] {
						continue
					}
					key := [2]string{a, b}
					index, exists := edges[key]
					if !exists {
						index = len(result.Edges)
						edges[key] = index
						result.Edges = append(result.Edges, ArtistMapEdge{A: a, B: b})
					}
					result.Edges[index].Plays += group.plays
				}
			}
		}
		slices.SortStableFunc(result.Edges, func(a, b ArtistMapEdge) int { return cmp.Compare(b.Plays, a.Plays) })
		return nil
	})
	return
}

type ArtistTrack struct {
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Plays   int64    `json:"plays"`
}

type ArtistTracks struct {
	Items      []ArtistTrack `json:"items"`
	NextOffset *int          `json:"next_offset"`
	Revision   int64         `json:"data_revision"`
}

func (s *Store) ReadArtistTracks(ctx context.Context, requested Bounds, artist string, limit, offset int) (result ArtistTracks, err error) {
	result.Items = make([]ArtistTrack, 0, limit)
	err = s.read(ctx, func(tx *sql.Tx) error {
		status, err := readHistoryStatus(ctx, tx)
		if err != nil {
			return err
		}
		result.Revision = status.Revision
		bounds, ok := status.Coverage.restrict(&requested)
		if !ok {
			return nil
		}
		filter, args := listenFilter(ListenQuery{Artist: artist}, bounds)
		rows, err := tx.QueryContext(ctx, "SELECT title, artists_json, count(*) AS plays"+filter+`
			GROUP BY title, artists_json ORDER BY plays DESC, title COLLATE BINARY, artists_json COLLATE BINARY LIMIT ? OFFSET ?`,
			append(args, limit+1, offset)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(result.Items) == limit {
				next := offset + limit
				result.NextOffset = &next
				break
			}
			var item ArtistTrack
			var credits string
			if err := rows.Scan(&item.Title, &credits, &item.Plays); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(credits), &item.Artists); err != nil {
				return err
			}
			result.Items = append(result.Items, item)
		}
		return rows.Err()
	})
	return
}
