package historyimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const MaxBytes = 48 << 20
const maxRows = 350_000

type Batch struct {
	Service string
	Files   [][]store.ListenInput
	Skipped int
	count   int
}

func Parse(format string, input io.Reader) (Batch, error) {
	return ParseContext(context.Background(), format, input)
}

func ParseContext(ctx context.Context, format string, input io.Reader) (Batch, error) {
	var batch Batch
	if format == "json" {
		reader := withoutBOM(input)
		for {
			first, err := reader.ReadByte()
			if err != nil {
				return Batch{}, fmt.Errorf("The history JSON could not be read: %w", err)
			}
			switch first {
			case ' ', '\t', '\r', '\n':
				continue
			case '{':
				format = "maloja"
			case '[':
				format = "spotify"
			default:
				return Batch{}, errors.New("Choose a Maloja or Spotify history JSON file.")
			}
			_ = reader.UnreadByte()
			input = reader
			break
		}
	}
	switch format {
	case "maloja":
		batch.Service = "maloja"
		if err := batch.maloja(withoutBOM(input)); err != nil {
			return Batch{}, err
		}
	case "maloja_sqlite":
		batch.Service = "maloja"
		if err := batch.malojaSQLite(ctx, input); err != nil {
			return Batch{}, err
		}
	case "lastfm":
		batch.Service = "lastfm"
		if err := batch.lastFM(withoutBOM(input)); err != nil {
			return Batch{}, err
		}
	case "spotify", "spotify_zip":
		batch.Service = "spotify"
		var err error
		if format == "spotify" {
			err = batch.spotify(withoutBOM(input))
		} else {
			err = batch.spotifyArchive(input)
		}
		if err != nil {
			return Batch{}, err
		}
	default:
		return Batch{}, errors.New("Choose a Maloja SQLite backup or JSON export, Last.fm CSV, or Spotify streaming history file.")
	}
	if batch.count == batch.Skipped {
		return Batch{}, errors.New("This file contains no dated music plays to import.")
	}
	return batch, nil
}

func withoutBOM(input io.Reader) *bufio.Reader {
	reader := bufio.NewReader(input)
	if prefix, _ := reader.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = reader.Discard(3)
	}
	return reader
}

func (b *Batch) checkRow() error {
	b.count++
	if b.count > maxRows {
		return errors.New("This upload exceeds 350,000 rows. Import the history in smaller files.")
	}
	return nil
}

func (b *Batch) lastFM(input io.Reader) error {
	r := csv.NewReader(input)
	r.FieldsPerRecord = -1
	first, err := r.Read()
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("The Last.fm file is not valid CSV: %w", err)
	}
	columns, header := lastFMColumns(first)
	line := 1
	row := first
	if header {
		if columns[0] == -1 || columns[2] == -1 || columns[3] == -1 {
			return errors.New("The Last.fm CSV needs artist, track and timestamp columns. The album column is optional.")
		}
		row, err = r.Read()
		line++
	} else if len(first) != 4 {
		return errors.New("A Last.fm CSV without headers must have four columns in artist, album, track, timestamp order.")
	}
	var rows []store.ListenInput
	for err == nil {
		if err := b.checkRow(); err != nil {
			return err
		}
		if len(row) != len(first) {
			return fmt.Errorf("Last.fm CSV record %d has the wrong number of columns.", line)
		}
		value := func(index int) string {
			if index < 0 {
				return ""
			}
			return row[index]
		}
		stamp := value(columns[3])
		at, ok := timestamp(stamp)
		if !ok && (strings.TrimSpace(stamp) == "" || strings.EqualFold(strings.TrimSpace(stamp), "unknown date")) {
			b.Skipped++
		} else {
			listen, valid := musicListen(at, value(columns[2]), value(columns[0]), value(columns[1]))
			if !ok || !valid {
				return fmt.Errorf("Last.fm CSV record %d has an invalid date, artist, track or album.", line)
			}
			rows = append(rows, listen)
		}
		row, err = r.Read()
		line++
	}
	if err != io.EOF {
		return fmt.Errorf("Last.fm CSV record %d could not be read: %w", line, err)
	}
	b.Files = append(b.Files, rows)
	return nil
}

// The username-only Last.fm to CSV exporter writes four columns without a header.
func lastFMColumns(first []string) ([4]int, bool) {
	columns := [4]int{-1, -1, -1, -1}
	for i, value := range first {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "artist", "artist_name":
			columns[0] = i
		case "album", "album_name":
			columns[1] = i
		case "track", "track_name", "title", "name":
			columns[2] = i
		case "date", "datetime", "time", "timestamp", "uts", "uts_timestamp", "utc_time", "played_at", "scrobble time":
			columns[3] = i
		}
	}
	recognized := 0
	for _, index := range columns {
		if index >= 0 {
			recognized++
		}
	}
	if recognized >= 2 {
		return columns, true
	}
	return [4]int{0, 1, 2, 3}, false
}

type spotifyEntry struct {
	EndTime string `json:"endTime"`
	Artist  string `json:"artistName"`
	Title   string `json:"trackName"`
	Played  *int64 `json:"msPlayed"`

	Timestamp      string `json:"ts"`
	TrackArtist    string `json:"master_metadata_album_artist_name"`
	TrackTitle     string `json:"master_metadata_track_name"`
	Album          string `json:"master_metadata_album_album_name"`
	ExtendedPlayed *int64 `json:"ms_played"`
}

func (b *Batch) spotify(input io.Reader) error {
	decoder := json.NewDecoder(input)
	start, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("The Spotify JSON could not be read: %w", err)
	}
	if start != json.Delim('[') {
		return errors.New("Choose a Spotify streaming history JSON file containing an array of plays.")
	}
	var rows []store.ListenInput
	for position := 1; decoder.More(); position++ {
		if err := b.checkRow(); err != nil {
			return err
		}
		var entry spotifyEntry
		if err := decoder.Decode(&entry); err != nil {
			return fmt.Errorf("Spotify JSON record %d could not be read: %w", position, err)
		}
		stamp, title, artist, ms := entry.EndTime, entry.Title, entry.Artist, entry.Played
		if entry.Timestamp != "" || entry.ExtendedPlayed != nil {
			stamp, title, artist, ms = entry.Timestamp, entry.TrackTitle, entry.TrackArtist, entry.ExtendedPlayed
		}
		at, ok := timestamp(stamp)
		if !ok || ms == nil || *ms < 0 {
			return fmt.Errorf("Spotify JSON record %d is missing a valid streaming time or play duration.", position)
		}
		if *ms == 0 || strings.TrimSpace(title) == "" || strings.TrimSpace(artist) == "" {
			b.Skipped++
			continue
		}
		listen, ok := musicListen(at, title, artist, entry.Album)
		if !ok {
			return fmt.Errorf("Spotify JSON record %d has an invalid track, artist or album.", position)
		}
		seconds := *ms / 1000
		listen.DurationSeconds = &seconds
		rows = append(rows, listen)
	}
	if _, err := decoder.Token(); err != nil {
		return fmt.Errorf("The Spotify JSON array is incomplete: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			err = errors.New("unexpected data after the array")
		}
		return fmt.Errorf("Expected one Spotify streaming history array: %w", err)
	}
	b.Files = append(b.Files, rows)
	return nil
}

func (b *Batch) spotifyArchive(input io.Reader) error {
	body, err := io.ReadAll(input)
	if err != nil {
		return fmt.Errorf("The Spotify archive could not be read: %w", err)
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return errors.New("Choose a valid Spotify ZIP archive or unzip it and select the streaming history JSON files.")
	}
	const maxExpanded = 160 << 20
	var expanded uint64
	for _, file := range archive.File {
		name := strings.ToLower(path.Base(file.Name))
		if !strings.HasSuffix(name, ".json") ||
			!(strings.HasPrefix(name, "streaminghistory") || strings.HasPrefix(name, "streaming_history_audio") || strings.HasPrefix(name, "endsong_")) ||
			strings.Contains(name, "podcast") || strings.Contains(name, "video") {
			continue
		}
		if len(b.Files) >= 64 || file.UncompressedSize64 > maxExpanded-expanded {
			return errors.New("This Spotify archive is too large. Unzip it and select the streaming history JSON files separately.")
		}
		entry, err := file.Open()
		if err != nil {
			return errors.New("A Spotify streaming history file in this archive could not be opened.")
		}
		expanded += file.UncompressedSize64
		limited := &io.LimitedReader{R: entry, N: int64(file.UncompressedSize64) + 1}
		err = b.spotify(withoutBOM(limited))
		_ = entry.Close()
		if err != nil {
			return err
		}
		if limited.N == 0 {
			return errors.New("A Spotify archive entry is larger than its declared size.")
		}
	}
	if len(b.Files) == 0 {
		return errors.New("No Spotify music streaming history JSON files were found in this archive.")
	}
	return nil
}

func timestamp(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if epoch, err := strconv.ParseInt(value, 10, 64); err == nil && epoch >= 0 {
		at := time.Unix(epoch, 0)
		if epoch >= 100_000_000_000 {
			at = time.UnixMilli(epoch)
		}
		return at, at.Year() < 9999
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04",
		"2 Jan 2006, 15:04", "2 Jan 2006, 15:04:05", "2 Jan 2006 15:04"} {
		if at, err := time.Parse(layout, value); err == nil && at.Year() >= 1970 && at.Year() < 9999 {
			return at, true
		}
	}
	return time.Time{}, false
}

func musicListen(at time.Time, title, artist, album string) (store.ListenInput, bool) {
	title, artist, album = strings.TrimSpace(title), strings.TrimSpace(artist), strings.TrimSpace(album)
	if title == "" || artist == "" {
		return store.ListenInput{}, false
	}
	for _, value := range []string{title, artist, album} {
		if !validText(value) {
			return store.ListenInput{}, false
		}
	}
	listen := store.ListenInput{PlayedAtUnix: at.Unix(), Title: title, Artists: []string{artist}}
	if album != "" {
		listen.Album = &album
	}
	return listen, true
}

func validText(value string) bool {
	return len(value) <= 4096 && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}
