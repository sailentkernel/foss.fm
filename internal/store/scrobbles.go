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

const measuredSecondsSQL = "coalesce((duration_played_ms + 500) / 1000, duration_seconds)"
const estimatedSecondsSQL = "coalesce(max(1, (track_length_ms + 500) / 1000), track_length_seconds)"
const listenColumns = "id, played_at_epoch, title, artists_json, album, " + measuredSecondsSQL +
	", album_artists_json, release_mbid, " + estimatedSecondsSQL

func (coverage Coverage) restrict(bounds *Bounds) (Bounds, bool) {
	if coverage.From == nil || coverage.To == nil {
		return Bounds{}, false
	}
	selected := Bounds{Start: *coverage.From, End: *coverage.To}
	if bounds != nil {
		selected.Start = max(selected.Start, bounds.Start)
		selected.End = min(selected.End, bounds.End)
	}
	return selected, selected.Start < selected.End
}

func listenFilter(query ListenQuery, bounds Bounds, orderByTime bool) (string, []any) {
	from := "listens"
	condition := []string{"played_at_epoch >= ?", "played_at_epoch < ?"}
	args := []any{bounds.Start, bounds.End}
	if query.Search != "" {
		condition = append(condition, `(instr(viewer_lower(CAST(title AS BLOB)), ?) > 0 OR instr(viewer_lower(CAST(album AS BLOB)), ?) > 0
			OR EXISTS (SELECT 1 FROM listen_artists AS credit
				WHERE credit.listen_id = listens.id AND instr(viewer_lower(CAST(credit.artist AS BLOB)), ?) > 0))`)
		needle := []byte(query.Search)
		args = append(args, needle, needle, needle)
	}
	if query.Artist != "" {
		if orderByTime {
			condition = append(condition, "EXISTS (SELECT 1 FROM listen_artists WHERE listen_id = listens.id AND artist = ?)")
		} else {
			from = "listen_artists AS credit CROSS JOIN listens ON listens.id = credit.listen_id"
			condition = append(condition, "credit.artist = ?")
		}
		args = append(args, query.Artist)
	}
	if query.Album != nil {
		if query.Album.ReleaseMBID != "" {
			condition = append(condition, "album IS NOT NULL AND release_mbid <> '' AND release_mbid = ?")
			args = append(args, query.Album.ReleaseMBID)
		} else {
			condition = append(condition, "release_mbid = '' AND album IS NOT NULL AND album = ? AND "+albumCreditsSQL+" = ?")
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
	return " FROM " + from + " WHERE " + strings.Join(condition, " AND "), args
}

func (s *Store) ListListens(ctx context.Context, query ListenQuery) (ListenPage, error) {
	result := ListenPage{Items: make([]Listen, 0, query.Limit+1)}
	err := s.read(ctx, func(tx *sql.Tx) error {
		var err error
		result.Coverage, err = readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		bounds, ok := result.Coverage.restrict(query.Bounds)
		if !ok {
			return nil
		}
		filter, args := listenFilter(query, bounds, true)
		rows, err := tx.QueryContext(ctx, "SELECT "+listenColumns+filter+
			" ORDER BY played_at_epoch DESC, id DESC LIMIT ?", append(args, query.Limit+1)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			row, err := scanListen(rows)
			if err != nil {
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

type listenerRow interface {
	Scan(...any) error
}

func scanListen(rows listenerRow, extra ...any) (row Listen, err error) {
	var artists, albumArtists string
	fields := []any{&row.ID, &row.PlayedAtUnix, &row.Title, &artists, &row.Album, &row.DurationSeconds,
		&albumArtists, &row.ReleaseMBID, &row.TrackLengthSeconds}
	if err = rows.Scan(append(fields, extra...)...); err == nil {
		err = json.Unmarshal([]byte(artists), &row.Artists)
	}
	if err == nil {
		err = json.Unmarshal([]byte(albumArtists), &row.AlbumArtists)
	}
	return
}
