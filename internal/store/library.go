package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

const albumCreditsSQL = `CASE WHEN json_array_length(album_artists_json) > 0 THEN album_artists_json ELSE artists_json END`
const albumIdentitySQL = `CASE WHEN release_mbid != '' THEN json_array(release_mbid)
	ELSE json_array(album, json(` + albumCreditsSQL + `)) END`

type LibraryEntry struct {
	Name        string   `json:"name"`
	Plays       int64    `json:"plays"`
	Artists     []string `json:"artists,omitempty"`
	ListenID    string   `json:"listen_id,omitempty"`
	ReleaseMBID string   `json:"release_mbid,omitempty"`
	Album       string   `json:"album,omitempty"`
}

type LibraryPage struct {
	Items      []LibraryEntry `json:"items"`
	NextOffset *int           `json:"next_offset"`
}

type LibraryQuery struct {
	Kind, Search, Sort string
	Limit, Offset      int
}

func (s *Store) SearchLibrary(ctx context.Context, query LibraryQuery) (result LibraryPage, err error) {
	var statement string
	switch query.Kind {
	case "artists":
		statement = `
			WITH credits AS (
				SELECT artists_json, sum(plays) AS plays FROM source
				WHERE first_at >= ?1 AND first_at < ?2
				GROUP BY artists_json
			)
			SELECT credit.value AS name, sum(plays) AS plays, '[]', '', '', '', credit.value AS result_identity
			FROM credits CROSS JOIN json_each(artists_json) AS credit
			WHERE credit.type = 'text'
			GROUP BY name HAVING instr(viewer_lower(CAST(name AS BLOB)), ?3) > 0`
	case "albums":
		statement = `
			WITH legacy AS (
				SELECT json_array(album, json(` + albumCreditsSQL + `)) AS identity, sum(plays) AS plays, max(max_id) AS representative
				FROM source
				WHERE release_mbid = '' AND album IS NOT NULL AND first_at >= ?1 AND first_at < ?2
					AND instr(viewer_lower(CAST(album AS BLOB)), ?3) > 0
				GROUP BY identity
			), editions AS (
				SELECT release_mbid, album, sum(plays) AS plays, max(max_id) AS listen_id
				FROM source
				WHERE release_mbid <> '' AND album IS NOT NULL AND first_at >= ?1 AND first_at < ?2
				GROUP BY release_mbid, album
			), grouped AS (
				SELECT identity, plays, representative FROM legacy
				UNION ALL
				SELECT json_array(release_mbid), sum(plays),
					max(listen_id) FILTER (WHERE instr(viewer_lower(CAST(album AS BLOB)), ?3) > 0) AS representative
				FROM editions GROUP BY release_mbid HAVING representative IS NOT NULL
			)
			SELECT album AS name, plays, ` + albumCreditsSQL + `, id, release_mbid, '', identity AS result_identity
			FROM grouped JOIN listens ON id = representative`
	case "tracks":
		statement = `
			WITH grouped AS (
				SELECT title, artists_json, sum(plays) AS plays,
					coalesce(max(max_id) FILTER (WHERE album IS NOT NULL), max(max_id)) AS representative
				FROM source
				WHERE first_at >= ?1 AND first_at < ?2 AND instr(viewer_lower(CAST(title AS BLOB)), ?3) > 0
				GROUP BY title, artists_json
			)
			SELECT grouped.title AS name, plays, grouped.artists_json, id, '', coalesce(album, ''),
				grouped.artists_json AS result_identity
			FROM grouped JOIN listens ON id = representative`
	}
	const byName = "viewer_lower(CAST(name AS BLOB)), name COLLATE BINARY, result_identity COLLATE BINARY"
	order := "plays DESC, " + byName
	if query.Sort == "name" {
		order = byName
	}
	result.Items = make([]LibraryEntry, 0, query.Limit)
	err = s.read(ctx, func(tx *sql.Tx) error {
		coverage, err := readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		bounds, ok := coverage.restrict(nil)
		if !ok {
			return nil
		}
		source, err := aggregateListens(ctx, tx, bounds)
		if err != nil {
			return err
		}
		statement = strings.ReplaceAll(statement, "FROM source", "FROM "+source)
		rows, err := tx.QueryContext(ctx, statement+" ORDER BY "+order+" LIMIT ?4 OFFSET ?5",
			bounds.Start, bounds.End, []byte(query.Search), query.Limit+1, query.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var entry LibraryEntry
			var artists, identity string
			if err := rows.Scan(&entry.Name, &entry.Plays, &artists, &entry.ListenID, &entry.ReleaseMBID, &entry.Album, &identity); err != nil {
				return err
			}
			if len(result.Items) == query.Limit {
				next := query.Offset + query.Limit
				result.NextOffset = &next
				break
			}
			if err := json.Unmarshal([]byte(artists), &entry.Artists); err != nil {
				return err
			}
			result.Items = append(result.Items, entry)
		}
		return rows.Err()
	})
	return
}
