package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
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
	limited := query
	limited.Limit++
	var err error
	result.Coverage, err = s.WalkListens(ctx, limited, func(row Listen) error {
		result.Items = append(result.Items, row)
		return nil
	})
	if len(result.Items) > query.Limit {
		result.HasMore = true
		result.Items = result.Items[:query.Limit]
	}
	return result, err
}

// WalkListens reads matching listens in chronological descending order from a single snapshot.
// A zero limit visits every match.
func (s *Store) WalkListens(ctx context.Context, query ListenQuery, visit func(Listen) error) (coverage Coverage, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		var err error
		coverage, err = readCoverage(ctx, tx)
		if err != nil {
			return err
		}
		bounds, ok := coverage.restrict(query.Bounds)
		if !ok {
			return nil
		}
		filter, args := listenFilter(query, bounds, true)
		statement := "SELECT " + listenColumns + filter + " ORDER BY played_at_epoch DESC, id DESC"
		if query.Limit > 0 {
			statement += " LIMIT ?"
			args = append(args, query.Limit)
		}
		rows, err := tx.QueryContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			row, err := scanListen(rows)
			if err != nil {
				return err
			}
			if err := visit(row); err != nil {
				return err
			}
		}
		return rows.Err()
	})
	return coverage, err
}

func (s *Store) UpdateListen(ctx context.Context, id string, input ListenInput, now time.Time) (listen Listen, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		prior, err := scanListen(tx.QueryRowContext(ctx, "SELECT "+listenColumns+" FROM listens WHERE id = ?", id))
		if err != nil {
			return err
		}
		input.Artists = preserveCreditOrder(prior.Artists, input.Artists)
		input.AlbumArtists = preserveCreditOrder(prior.AlbumArtists, input.AlbumArtists)
		// A release ID only describes the original album title and credits.
		release := prior.ReleaseMBID
		if !sameAlbumTitle(prior.Album, input.Album) || !slices.Equal(albumCredits(prior.ListenInput), albumCredits(input)) {
			release = ""
		}
		listen, err = scanListen(tx.QueryRowContext(ctx, `
			UPDATE listens SET played_at_epoch = ?1, title = ?2, artists_json = ?3, album = ?4,
				album_artists_json = ?5, release_mbid = ?6,
				duration_played_ms = CASE WHEN `+measuredSecondsSQL+` IS ?7 THEN duration_played_ms END,
				duration_seconds = ?7,
				track_length_ms = CASE WHEN `+estimatedSecondsSQL+` IS ?8 THEN track_length_ms END,
				track_length_seconds = ?8
			WHERE id = ?9 RETURNING `+listenColumns, input.PlayedAtUnix, input.Title, string(jsonTuple(input.Artists)), input.Album,
			string(jsonTuple(input.AlbumArtists)), release, input.DurationSeconds, input.TrackLengthSeconds, id))
		if err != nil {
			return err
		}
		if !slices.Equal(prior.Artists, input.Artists) {
			if _, err := tx.ExecContext(ctx, "DELETE FROM listen_artists WHERE listen_id = ?", id); err != nil {
				return err
			}
			for _, artist := range input.Artists {
				if _, err := tx.ExecContext(ctx, "INSERT INTO listen_artists (listen_id, artist) VALUES (?, ?)", id, artist); err != nil {
					return err
				}
			}
		}
		return updateLocalCoverage(ctx, tx, now)
	})
	return listen, err
}

func preserveCreditOrder(prior, canonical []string) []string {
	if slices.IsSorted(prior) {
		return canonical
	}
	sorted := slices.Clone(prior)
	slices.Sort(sorted)
	if slices.Equal(sorted, canonical) {
		return prior
	}
	return canonical
}

func sameAlbumTitle(left, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func albumCredits(input ListenInput) []string {
	if len(input.AlbumArtists) > 0 {
		return input.AlbumArtists
	}
	return input.Artists
}

func (s *Store) DeleteListen(ctx context.Context, id string, now time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var deleted string
		err := tx.QueryRowContext(ctx, "DELETE FROM listens WHERE id = ? RETURNING id", id).Scan(&deleted)
		if errors.Is(err, sql.ErrNoRows) {
			// A retry after a successful deletion is harmless.
			return tx.QueryRowContext(ctx, "SELECT id FROM deleted_listens WHERE id = ?", id).Scan(&deleted)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO deleted_listens (id) VALUES (?)", deleted); err != nil {
			return err
		}
		return updateLocalCoverage(ctx, tx, now)
	})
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
