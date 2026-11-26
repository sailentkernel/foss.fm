package historyimport

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	maxSQLiteCredits      = 64
	maxSQLiteCatalogBytes = 24 << 20
	maxSQLiteDecodedBytes = 96 << 20
)

var ErrSQLiteImportSize = errors.New("The Maloja backup exceeds the decoded history or artist credit limit. Import smaller files.")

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
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1&_pragma=trusted_schema(OFF)&_pragma=cell_size_check(ON)&_pragma=cache_size(-2048)&_pragma=automatic_index(OFF)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return errors.New("The Maloja SQLite backup could not be opened.")
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return errors.New("The Maloja SQLite backup could not be opened.")
	}
	defer conn.Close()
	if _, err := sqlite.Limit(conn, sqlite3.SQLITE_LIMIT_LENGTH, 128<<10); err != nil {
		return errors.New("The Maloja SQLite backup could not be opened.")
	}

	var tables int
	err = conn.QueryRowContext(ctx, `
		SELECT count(*) FROM pragma_table_list
		WHERE schema = 'main' AND type = 'table'
		  AND name IN ('scrobbles', 'tracks', 'artists', 'trackartists', 'albums', 'albumartists')
	`).Scan(&tables)
	if err != nil || tables != 6 {
		return errors.New("Choose the malojadb.sqlite file from a Maloja backup.")
	}

	if err := checkMalojaColumns(ctx, conn); err != nil {
		return err
	}
	catalogBudget := maxSQLiteCatalogBytes
	trackCredits, err := readMalojaCredits(ctx, conn, `
		SELECT c.track_id, a.name FROM trackartists c NOT INDEXED
		CROSS JOIN artists a NOT INDEXED ON a.id = c.artist_id`, &catalogBudget)
	if err != nil {
		return err
	}
	albumCredits, err := readMalojaCredits(ctx, conn, `
		SELECT c.album_id, a.name FROM albumartists c NOT INDEXED
		CROSS JOIN artists a NOT INDEXED ON a.id = c.artist_id`, &catalogBudget)
	if err != nil {
		return err
	}

	rows, err := conn.QueryContext(ctx, `
		SELECT s.timestamp, s.duration, coalesce(t.title, ''), nullif(t.length, 0), t.id, al.albtitle, al.id
		FROM scrobbles s NOT INDEXED
		LEFT JOIN tracks t NOT INDEXED ON t.id = s.track_id
		LEFT JOIN albums al NOT INDEXED ON al.id = t.album_id
	`)
	if err != nil {
		return errors.New("The Maloja SQLite backup has an unsupported or damaged schema.")
	}
	defer rows.Close()

	var listens []store.ListenInput
	budget := maxSQLiteDecodedBytes
	for position := 1; rows.Next(); position++ {
		if err := b.checkRow(); err != nil {
			return err
		}
		var scrobble malojaScrobble
		var album sql.NullString
		var trackID, albumID sql.NullInt64
		if err := rows.Scan(&scrobble.Time, &scrobble.Duration, &scrobble.Track.Title, &scrobble.Track.Length,
			&trackID, &album, &albumID); err != nil || !trackID.Valid {
			return fmt.Errorf("Maloja SQLite scrobble %d could not be read.", position)
		}
		scrobble.Track.Artists = trackCredits[trackID.Int64]
		// Count repeated metadata too. The history write stores text and
		// artist credits separately for each listen.
		budget -= 192 + len(scrobble.Track.Title) + len(album.String)
		for _, name := range scrobble.Track.Artists {
			budget -= 32 + len(name)
		}
		if album.Valid {
			scrobble.Track.Album = &malojaAlbum{Title: album.String, Artists: albumCredits[albumID.Int64]}
			for _, name := range scrobble.Track.Album.Artists {
				budget -= 32 + len(name)
			}
		}
		if budget < 0 {
			return ErrSQLiteImportSize
		}
		listen, ok := scrobble.listen()
		if !ok {
			return fmt.Errorf("Maloja SQLite scrobble %d has an invalid timestamp, track, artist, album or duration.", position)
		}
		listens = append(listens, listen)
	}
	if err := rows.Err(); err != nil {
		return malojaReadError(err)
	}
	slices.SortStableFunc(listens, func(a, b store.ListenInput) int {
		return cmp.Compare(a.PlayedAtUnix, b.PlayedAtUnix)
	})
	b.Files = append(b.Files, listens)
	return nil
}

func checkMalojaColumns(ctx context.Context, conn *sql.Conn) error {
	// Match Maloja's ordinary columns and integer primary keys. This keeps
	// joins one-to-one and avoids evaluating generated columns from the upload.
	for _, table := range []struct {
		name, required string
		count          int
		key            string
	}{
		{"scrobbles", "'timestamp', 'duration', 'track_id'", 3, "timestamp"},
		{"tracks", "'id', 'title', 'length', 'album_id'", 4, "id"},
		{"artists", "'id', 'name'", 2, "id"},
		{"albums", "'id', 'albtitle'", 2, "id"},
		{"trackartists", "'track_id', 'artist_id'", 2, ""},
		{"albumartists", "'album_id', 'artist_id'", 2, ""},
	} {
		var columns, keys, integerKey int
		err := conn.QueryRowContext(ctx, `
			SELECT count(*) FILTER (WHERE hidden = 0 AND name IN (`+table.required+`)),
				count(*) FILTER (WHERE pk > 0),
				count(*) FILTER (WHERE pk = 1 AND name = ?2 AND upper(type) = 'INTEGER')
			FROM pragma_table_xinfo(?1, 'main')`, table.name, table.key).Scan(&columns, &keys, &integerKey)
		if err != nil || columns != table.count || (table.key != "" && (keys != 1 || integerKey != 1)) {
			return errors.New("The Maloja SQLite backup has an unsupported or damaged schema.")
		}
	}
	return nil
}

func readMalojaCredits(ctx context.Context, conn *sql.Conn, query string, budget *int) (map[int64][]string, error) {
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, malojaReadError(err)
	}
	defer rows.Close()
	credits := make(map[int64][]string)
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil || !validText(name) {
			return nil, errors.New("The Maloja SQLite backup contains invalid artist credits.")
		}
		*budget -= 64 + len(name)
		if *budget < 0 || len(credits[id]) == maxSQLiteCredits {
			return nil, ErrSQLiteImportSize
		}
		credits[id] = append(credits[id], name)
	}
	if err := rows.Err(); err != nil {
		return nil, malojaReadError(err)
	}
	for _, names := range credits {
		slices.Sort(names)
	}
	return credits, nil
}

func malojaReadError(err error) error {
	var dbError *sqlite.Error
	if errors.As(err, &dbError) && dbError.Code() == sqlite3.SQLITE_TOOBIG {
		return ErrSQLiteImportSize
	}
	return errors.New("The Maloja SQLite backup could not be read completely.")
}
