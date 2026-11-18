package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
			SELECT artist AS name, count(*) AS plays, '[]', '', '', '', artist AS result_identity
			FROM covered_listens JOIN listen_artists ON listen_id = id
			WHERE instr(viewer_lower(CAST(artist AS BLOB)), ?) > 0
			GROUP BY artist`
	case "albums":
		statement = `
			WITH matching AS (
				SELECT id, album, release_mbid, ` + albumCreditsSQL + ` AS credits, ` + albumIdentitySQL + ` AS identity,
					instr(viewer_lower(CAST(album AS BLOB)), ?) > 0 AS matches FROM covered_listens
				WHERE album IS NOT NULL
			), grouped AS (
				SELECT identity, count(*) AS plays, max(id) FILTER (WHERE matches) AS representative
				FROM matching GROUP BY identity
				HAVING representative IS NOT NULL
			)
			SELECT album AS name, plays, credits, id, release_mbid, '', matching.identity AS result_identity
			FROM grouped JOIN matching ON id = representative`
	case "tracks":
		statement = `
			WITH grouped AS (
				SELECT title, artists_json, count(*) AS plays,
					coalesce(max(id) FILTER (WHERE album IS NOT NULL), max(id)) AS representative
				FROM covered_listens
				WHERE instr(viewer_lower(CAST(title AS BLOB)), ?) > 0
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
		rows, err := tx.QueryContext(ctx, statement+" ORDER BY "+order+" LIMIT ? OFFSET ?",
			[]byte(query.Search), query.Limit+1, query.Offset)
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
