package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

type CatalogQuery struct {
	Bounds
	Sort          string
	Limit, Offset int
	Covers        bool
	PositiveOnly  bool
}

type CatalogAlbums struct {
	Items      []AlbumSummary
	NextOffset *int
	Revision   int64
}

type CatalogArtist struct {
	Name                      string
	Plays, Tracks             int64
	Seconds, Known, Estimated int64
	Recent                    int64
	Cover                     *AlbumSummary
}

type CatalogArtists struct {
	Items      []CatalogArtist
	NextOffset *int
	Count      int64
	TotalCount int64
	Total      int64
	Revision   int64
}

func (s *Store) BrowseAlbums(ctx context.Context, query CatalogQuery) (page CatalogAlbums, err error) {
	page.Items = make([]AlbumSummary, 0, query.Limit)
	err = s.read(ctx, func(tx *sql.Tx) error {
		status, err := readHistoryStatus(ctx, tx)
		if err != nil {
			return err
		}
		page.Revision = status.Revision
		bounds, ok := status.Coverage.restrict(&query.Bounds)
		if !ok {
			return nil
		}
		source, err := aggregateListens(ctx, tx, bounds)
		if err != nil {
			return err
		}
		order := "plays DESC, latest DESC, album_key COLLATE BINARY"
		switch query.Sort {
		case "recent":
			order = "substr(latest, 1, 12) DESC, plays DESC, album_key COLLATE BINARY"
		case "latest":
			order = "latest DESC"
		case "top":
			order = "plays DESC, album_key COLLATE BINARY"
		}
		rows, err := tx.QueryContext(ctx, `
			WITH ranked AS (
				SELECT `+albumIdentitySQL+` AS album_key, sum(plays) AS plays, max(latest) AS latest
				FROM `+source+`
				WHERE album IS NOT NULL AND first_at >= ? AND first_at < ?
				GROUP BY album_key
				ORDER BY `+order+` LIMIT ? OFFSET ?
			)
			SELECT album_key, album, `+albumCreditsSQL+`, release_mbid, id, plays
			FROM ranked JOIN listens ON id = substr(latest, 13)
			ORDER BY `+order, bounds.Start, bounds.End, query.Limit+1, query.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(page.Items) == query.Limit {
				next := query.Offset + query.Limit
				page.NextOffset = &next
				break
			}
			item, err := scanAlbumSummary(rows)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, item)
		}
		return rows.Err()
	})
	return
}

func (s *Store) BrowseArtists(ctx context.Context, query CatalogQuery) (page CatalogArtists, err error) {
	page.Items = make([]CatalogArtist, 0, query.Limit)
	err = s.read(ctx, func(tx *sql.Tx) error {
		status, err := readHistoryStatus(ctx, tx)
		if err != nil {
			return err
		}
		page.Revision = status.Revision
		bounds, ok := status.Coverage.restrict(&query.Bounds)
		if !ok {
			return nil
		}

		source, err := aggregateListens(ctx, tx, bounds)
		if err != nil {
			return err
		}
		metric, order := "plays", "plays"
		switch query.Sort {
		case "seconds":
			metric, order = "seconds", "seconds"
		case "recent":
			order = "recent"
		}
		predicate := "1"
		if query.PositiveOnly {
			predicate = metric + " > 0"
		}
		rows, err := tx.QueryContext(ctx, `
			WITH tracks AS (
				SELECT artists_json, sum(plays) AS plays, max(recent) AS recent,
					total(seconds) AS seconds, sum(known) AS known, sum(estimated) AS estimated
				FROM `+source+` WHERE first_at >= ? AND first_at < ?
				GROUP BY title, artists_json
			), artists AS MATERIALIZED (
				SELECT credit.value AS name, sum(plays) AS plays, count(*) AS tracks, max(recent) AS recent,
					cast(total(seconds) AS INTEGER) AS seconds, sum(known) AS known, sum(estimated) AS estimated
				FROM tracks CROSS JOIN json_each(artists_json) AS credit WHERE credit.type = 'text'
				GROUP BY name
			), ranked AS (
				SELECT * FROM artists WHERE `+predicate+`
				ORDER BY `+order+` DESC, name COLLATE BINARY LIMIT ? OFFSET ?
			), summary AS (
				SELECT count(*) AS total_count, count(*) FILTER (WHERE `+predicate+`) AS count,
					cast(total(`+metric+`) AS INTEGER) AS total FROM artists
			)
			SELECT name, coalesce(plays, 0), coalesce(tracks, 0), coalesce(recent, 0), coalesce(seconds, 0),
				coalesce(known, 0), coalesce(estimated, 0), summary.total_count, summary.count, summary.total
			FROM summary LEFT JOIN ranked ON true
			ORDER BY `+order+` DESC, name COLLATE BINARY`, bounds.Start, bounds.End, query.Limit, query.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name *string
			var item CatalogArtist
			if err := rows.Scan(&name, &item.Plays, &item.Tracks, &item.Recent, &item.Seconds, &item.Known, &item.Estimated,
				&page.TotalCount, &page.Count, &page.Total); err != nil {
				return err
			}
			if name != nil {
				item.Name = *name
				page.Items = append(page.Items, item)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if next := query.Offset + len(page.Items); int64(next) < page.Count {
			page.NextOffset = &next
		}
		if query.Covers && len(page.Items) != 0 {
			return catalogArtistCovers(ctx, tx, bounds, source, page.Items)
		}
		return nil
	})
	return
}

func catalogArtistCovers(ctx context.Context, tx *sql.Tx, bounds Bounds, source string, artists []CatalogArtist) error {
	names := make([]string, len(artists))
	for i, artist := range artists {
		names[i] = artist.Name
	}
	rows, err := tx.QueryContext(ctx, `
		WITH grouped AS (
			SELECT credit.value AS artist, `+albumIdentitySQL+` AS album_key,
				sum(plays) AS plays, max(latest) AS latest
			FROM `+source+` CROSS JOIN json_each(artists_json) AS credit
			WHERE album IS NOT NULL AND first_at >= ? AND first_at < ?
				AND credit.value IN (SELECT value FROM json_each(?))
			GROUP BY artist, album_key
		), ranked AS (
			SELECT artist, album_key, album, `+albumCreditsSQL+` AS credits, release_mbid, id, plays,
				row_number() OVER (PARTITION BY artist ORDER BY plays DESC, album COLLATE BINARY,
					`+albumCreditsSQL+` COLLATE BINARY, album_key COLLATE BINARY) AS position
			FROM grouped JOIN listens ON id = substr(latest, 13)
		)
		SELECT album_key, album, credits, release_mbid, id, plays, artist FROM ranked WHERE position = 1`,
		bounds.Start, bounds.End, string(jsonTuple(names)))
	if err != nil {
		return err
	}
	defer rows.Close()
	covers := make(map[string]*AlbumSummary, len(artists))
	for rows.Next() {
		var name string
		album, err := scanAlbumSummary(rows, &name)
		if err != nil {
			return err
		}
		covers[name] = &album
	}
	for i := range artists {
		artists[i].Cover = covers[artists[i].Name]
	}
	return rows.Err()
}

func scanAlbumSummary(row listenerRow, extra ...any) (item AlbumSummary, err error) {
	var credits string
	fields := []any{&item.Key, &item.Title, &credits, &item.ReleaseMBID, &item.ListenID, &item.Plays}
	if err = row.Scan(append(fields, extra...)...); err == nil {
		err = json.Unmarshal([]byte(credits), &item.Artists)
	}
	return
}
