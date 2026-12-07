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
	Artist          string
	Album           *AlbumIdentity
	Track           *TrackIdentity
	Bounds          *Bounds
	Search          string
	ExcludedArtists []string
	Before          *Position
	Limit           int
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

func listenFilter(query ListenQuery, bounds Bounds) (string, []any) {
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
		condition = append(condition, "credit.artist = ?")
		args = append(args, query.Artist)
		if useArtistTime(query) {
			from = "listen_artists AS credit CROSS JOIN listens ON listens.id = credit.listen_id"
			condition[0], condition[1] = "credit.artist_played_at >= ?", "credit.artist_played_at < ?"
		} else {
			from += " CROSS JOIN listen_artists AS credit ON credit.listen_id = listens.id"
		}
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
		columns := "played_at_epoch, id"
		if useArtistTime(query) {
			columns = "credit.artist_played_at, credit.listen_id"
		}
		condition = append(condition, "("+columns+") < (?, ?)")
		args = append(args, query.Before.PlayedAtUnix, query.Before.ID)
	}
	filter := " FROM " + from + " WHERE " + strings.Join(condition, " AND ")
	if len(query.ExcludedArtists) != 0 {
		filter += excludedCreditsSQL("artists_json")
		args = append(args, string(jsonTuple(query.ExcludedArtists)))
	}
	return filter, args
}

// A selective search can seek by recording before applying the exact album and
// credit filter. Common queries keep the chronological index and stop at the page limit.
func searchRecordingMatches(ctx context.Context, tx *sql.Tx, needle string) (string, error) {
	var dirty bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM listen_rollup_dirty)").Scan(&dirty); err != nil || dirty {
		return "", err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT title, artists_json FROM listen_rollups
		WHERE instr(viewer_lower(CAST(title AS BLOB)), ?1) > 0
			OR instr(viewer_lower(CAST(album AS BLOB)), ?1) > 0
			OR EXISTS (SELECT 1 FROM json_each(artists_json)
				WHERE instr(viewer_lower(CAST(value AS BLOB)), ?1) > 0)
		LIMIT 33`, []byte(needle))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	candidates := make([][2]string, 0, 32)
	for rows.Next() {
		var entry [2]string
		if err := rows.Scan(&entry[0], &entry[1]); err != nil {
			return "", err
		}
		candidates = append(candidates, entry)
	}
	if err := rows.Err(); err != nil || len(candidates) > 32 {
		return "", err
	}
	return string(jsonTuple(candidates)), nil
}

func useArtistTime(query ListenQuery) bool {
	return query.Artist != "" && query.Album == nil && query.Track == nil
}

func listenOrder(query ListenQuery) string {
	if useArtistTime(query) {
		return " ORDER BY credit.artist_played_at DESC, credit.listen_id DESC"
	}
	return " ORDER BY played_at_epoch DESC, id DESC"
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
		filter, args := listenFilter(query, bounds)
		prefix := ""
		if query.Search != "" && query.Artist == "" && query.Album == nil && query.Track == nil {
			matches, err := searchRecordingMatches(ctx, tx, query.Search)
			if err != nil {
				return err
			}
			if matches != "" {
				prefix = "WITH matching AS (SELECT value->>0 AS matching_title, value->>1 AS matching_credits FROM json_each(?)) "
				filter = strings.Replace(filter, " FROM listens ", " FROM matching CROSS JOIN listens INDEXED BY listens_track_time ON title = matching_title AND artists_json = matching_credits ", 1)
				args = append([]any{matches}, args...)
			}
		}
		rows, err := tx.QueryContext(ctx, prefix+"SELECT "+listenColumns+filter+
			listenOrder(query)+" LIMIT ?", append(args, query.Limit+1)...)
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
