package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type ListenInput struct {
	PlayedAtUnix       int64
	Title              string
	Artists            []string
	Album              *string
	DurationSeconds    *int64
	TrackLengthSeconds *int64
	AlbumArtists       []string
	ReleaseMBID        string
}

func jsonTuple(value any) []byte {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	// The caller supplies only strings, integers, pointers to them and slices of them.
	if err := encoder.Encode(value); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
}

func (r ListenInput) Identity() string {
	hash := sha256.Sum256(jsonTuple([]any{r.PlayedAtUnix, r.Title, r.Artists, r.Album, r.DurationSeconds}))
	return hex.EncodeToString(hash[:])
}

// Keep the existing listen IDs stable across an upgrade, even when Maloja
// starts providing artwork identifiers.
func (r ListenInput) ScanIdentity() string {
	return string(jsonTuple([]any{r.Identity(), r.AlbumArtists, r.ReleaseMBID, r.TrackLengthSeconds}))
}

type Position struct {
	PlayedAtUnix int64
	ID           string
}

type Bounds struct {
	Start, End int64
}

type TrackIdentity struct {
	Title   string
	Artists []string
}

type AlbumIdentity struct {
	ReleaseMBID string
	Title       string
	Artists     []string
}

type ListenQuery struct {
	Artist string
	Album  *AlbumIdentity
	Track  *TrackIdentity
	Bounds *Bounds
	Search string
	Before *Position
	Limit  int
}

type Listen struct {
	ID string
	ListenInput
}

type ListenPage struct {
	Items    []Listen
	Coverage Coverage
	HasMore  bool
}

func (s *Store) ListListens(ctx context.Context, query ListenQuery) (ListenPage, error) {
	result := ListenPage{Items: make([]Listen, 0, query.Limit+1)}
	condition := []string{"1 = 1"}
	var args []any
	if query.Bounds != nil {
		condition = append(condition, "played_at_epoch >= ? AND played_at_epoch < ?")
		args = append(args, query.Bounds.Start, query.Bounds.End)
	}
	if query.Search != "" {
		condition = append(condition, `(instr(viewer_lower(CAST(title AS BLOB)), ?) > 0 OR instr(viewer_lower(CAST(album AS BLOB)), ?) > 0
			OR EXISTS (SELECT 1 FROM listen_artists AS credit
				WHERE credit.listen_id = listens.id AND instr(viewer_lower(CAST(credit.artist AS BLOB)), ?) > 0))`)
		needle := []byte(query.Search)
		args = append(args, needle, needle, needle)
	}
	if query.Artist != "" {
		condition = append(condition, "EXISTS (SELECT 1 FROM listen_artists WHERE listen_id = listens.id AND artist = ?)")
		args = append(args, query.Artist)
	}
	if query.Album != nil {
		if query.Album.ReleaseMBID != "" {
			condition = append(condition, "album IS NOT NULL AND release_mbid = ?")
			args = append(args, query.Album.ReleaseMBID)
		} else {
			condition = append(condition, "release_mbid = '' AND album = ? AND "+albumCreditsSQL+" = ?")
			args = append(args, query.Album.Title, string(jsonTuple(query.Album.Artists)))
		}
	}
	if query.Track != nil {
		condition = append(condition, "title = ? AND artists_json = ?")
		args = append(args, query.Track.Title, string(jsonTuple(query.Track.Artists)))
	}
	if query.Before != nil {
		condition = append(condition, "(played_at_epoch, id) < (?, ?)")
		args = append(args, query.Before.PlayedAtUnix, query.Before.ID)
	}
	args = append(args, query.Limit+1)
	err := s.read(ctx, func(tx *sql.Tx) error {
		var err error
		result.Coverage, err = readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id, played_at_epoch, title, artists_json, album, duration_seconds, album_artists_json, release_mbid, track_length_seconds
			FROM covered_listens AS listens
			WHERE `+strings.Join(condition, " AND ")+`
			ORDER BY played_at_epoch DESC, id DESC LIMIT ?`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row Listen
			var artists, albumArtists string
			if err := rows.Scan(&row.ID, &row.PlayedAtUnix, &row.Title, &artists, &row.Album, &row.DurationSeconds,
				&albumArtists, &row.ReleaseMBID, &row.TrackLengthSeconds); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(artists), &row.Artists); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(albumArtists), &row.AlbumArtists); err != nil {
				return err
			}
			result.Items = append(result.Items, row)
		}
		return rows.Err()
	})
	if len(result.Items) > query.Limit {
		result.HasMore = true
		result.Items = result.Items[:query.Limit]
	}
	return result, err
}
