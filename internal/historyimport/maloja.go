package historyimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type malojaScrobble struct {
	Time     *int64      `json:"time"`
	Duration *int64      `json:"duration"`
	Track    malojaTrack `json:"track"`
}

type malojaTrack struct {
	Title   string       `json:"title"`
	Artists []string     `json:"artists"`
	Length  *int64       `json:"length"`
	Album   *malojaAlbum `json:"album"`
}

type malojaAlbum struct {
	Title   string   `json:"albumtitle"`
	Artists []string `json:"artists"`
}

func (b *Batch) maloja(input io.Reader) error {
	d := json.NewDecoder(input)
	invalid := errors.New("Choose the JSON file from maloja export containing a scrobbles array.")
	token, err := d.Token()
	if err != nil {
		return fmt.Errorf("The Maloja JSON could not be read: %w", err)
	}
	if token != json.Delim('{') {
		return invalid
	}
	found := false
	var rows []store.ListenInput
	for d.More() {
		field, err := d.Token()
		if err != nil {
			return fmt.Errorf("The Maloja JSON could not be read: %w", err)
		}
		if field != "scrobbles" {
			if err := d.Decode(new(json.RawMessage)); err != nil {
				return fmt.Errorf("The Maloja JSON could not be read: %w", err)
			}
			continue
		}
		token, err := d.Token()
		if err != nil {
			return fmt.Errorf("The Maloja scrobbles could not be read: %w", err)
		}
		if found || token != json.Delim('[') {
			return invalid
		}
		found = true
		for position := 1; d.More(); position++ {
			if err := b.checkRow(); err != nil {
				return err
			}
			var scrobble malojaScrobble
			if err := d.Decode(&scrobble); err != nil {
				return fmt.Errorf("Maloja scrobble %d could not be read: %w", position, err)
			}
			row, ok := scrobble.listen()
			if !ok {
				return fmt.Errorf("Maloja scrobble %d has an invalid timestamp, track, artist, album or duration.", position)
			}
			rows = append(rows, row)
		}
		if _, err := d.Token(); err != nil {
			return fmt.Errorf("The Maloja scrobbles array is incomplete: %w", err)
		}
	}
	if _, err := d.Token(); err != nil {
		return fmt.Errorf("The Maloja JSON object is incomplete: %w", err)
	}
	if _, err := d.Token(); err != io.EOF {
		if err != nil {
			return fmt.Errorf("The Maloja JSON could not be read: %w", err)
		}
		return invalid
	}
	if !found {
		return invalid
	}
	b.Files = append(b.Files, rows)
	return nil
}

func (s malojaScrobble) listen() (store.ListenInput, bool) {
	if s.Time == nil || *s.Time < 0 || time.Unix(*s.Time, 0).Year() >= 9999 ||
		(s.Duration != nil && *s.Duration < 0) || (s.Track.Length != nil && *s.Track.Length < 0) ||
		len(s.Track.Artists) == 0 {
		return store.ListenInput{}, false
	}
	var album string
	if s.Track.Album != nil {
		album = s.Track.Album.Title
	}
	row, ok := musicListen(time.Unix(*s.Time, 0), s.Track.Title, s.Track.Artists[0], album)
	if !ok {
		return store.ListenInput{}, false
	}
	row.Artists, ok = importCredits(s.Track.Artists)
	if !ok {
		return store.ListenInput{}, false
	}
	if s.Track.Album != nil {
		row.AlbumArtists, ok = importCredits(s.Track.Album.Artists)
	}
	row.DurationSeconds, row.TrackLengthSeconds = s.Duration, s.Track.Length
	return row, ok
}

func importCredits(input []string) ([]string, bool) {
	credits := make([]string, 0, len(input))
	seen := make(map[string]struct{}, len(input))
	for _, value := range input {
		value = strings.TrimSpace(value)
		if value == "" || !validText(value) {
			return nil, false
		}
		if _, exists := seen[value]; !exists {
			seen[value] = struct{}{}
			credits = append(credits, value)
		}
	}
	return credits, true
}
