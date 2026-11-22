package historyimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (b *Batch) malojaSQLite(ctx context.Context, input io.Reader) error {
	file, err := os.CreateTemp("", "viewer-maloja-*.sqlite")
	if err != nil {
		return errors.New("The server could not stage the Maloja SQLite backup.")
	}
	defer os.Remove(file.Name())
	size, copyErr := io.Copy(file, io.LimitReader(input, MaxBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return fmt.Errorf("The Maloja SQLite backup could not be read: %w", copyErr)
	}
	if size > MaxBytes {
		return errors.New("Choose a file no larger than 48 MiB.")
	}
	if closeErr != nil {
		return errors.New("The server could not stage the Maloja SQLite backup.")
	}
	path, err := filepath.Abs(file.Name())
	if err != nil {
		return err
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1&_pragma=trusted_schema(OFF)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return errors.New("The Maloja SQLite backup could not be opened.")
	}
	defer db.Close()

	var tables int
	err = db.QueryRowContext(ctx, `
		SELECT count(*) FROM pragma_table_list
		WHERE schema = 'main' AND type = 'table'
		  AND name IN ('scrobbles', 'tracks', 'artists', 'trackartists', 'albums', 'albumartists')
	`).Scan(&tables)
	if err != nil || tables != 6 {
		return errors.New("Choose the malojadb.sqlite file from a Maloja backup.")
	}

	rows, err := db.QueryContext(ctx, `
		WITH track_credits AS (
			SELECT ta.track_id, json_group_array(a.name ORDER BY a.name) AS names
			FROM trackartists ta JOIN artists a ON a.id = ta.artist_id
			GROUP BY ta.track_id
		), album_credits AS (
			SELECT aa.album_id, json_group_array(a.name ORDER BY a.name) AS names
			FROM albumartists aa JOIN artists a ON a.id = aa.artist_id
			GROUP BY aa.album_id
		)
		SELECT s.timestamp, s.duration, coalesce(t.title, ''), nullif(t.length, 0),
		       coalesce(tc.names, '[]'), al.albtitle, coalesce(ac.names, '[]')
		FROM scrobbles s
		LEFT JOIN tracks t ON t.id = s.track_id
		LEFT JOIN track_credits tc ON tc.track_id = t.id
		LEFT JOIN albums al ON al.id = t.album_id
		LEFT JOIN album_credits ac ON ac.album_id = al.id
		ORDER BY s.timestamp
	`)
	if err != nil {
		return errors.New("The Maloja SQLite backup has an unsupported or damaged schema.")
	}
	defer rows.Close()

	var listens []store.ListenInput
	for position := 1; rows.Next(); position++ {
		if err := b.checkRow(); err != nil {
			return err
		}
		var scrobble malojaScrobble
		var album sql.NullString
		var artists, albumArtists string
		if err := rows.Scan(&scrobble.Time, &scrobble.Duration, &scrobble.Track.Title, &scrobble.Track.Length,
			&artists, &album, &albumArtists); err != nil {
			return fmt.Errorf("Maloja SQLite scrobble %d could not be read.", position)
		}
		if err := json.Unmarshal([]byte(artists), &scrobble.Track.Artists); err != nil {
			return fmt.Errorf("Maloja SQLite scrobble %d has invalid artist credits.", position)
		}
		if album.Valid {
			scrobble.Track.Album = &malojaAlbum{Title: album.String}
			if err := json.Unmarshal([]byte(albumArtists), &scrobble.Track.Album.Artists); err != nil {
				return fmt.Errorf("Maloja SQLite scrobble %d has invalid album artist credits.", position)
			}
		}
		listen, ok := scrobble.listen()
		if !ok {
			return fmt.Errorf("Maloja SQLite scrobble %d has an invalid timestamp, track, artist, album or duration.", position)
		}
		listens = append(listens, listen)
	}
	if err := rows.Err(); err != nil {
		return errors.New("The Maloja SQLite backup could not be read completely.")
	}
	b.Files = append(b.Files, listens)
	return nil
}
