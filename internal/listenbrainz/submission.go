package listenbrainz

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const (
	MaxPayloadBytes = 10_240_000
	maxListenBytes  = 10_240
	maxListens      = 1000
	maxDurationMS   = 2_073_600_000
)

type Submission struct {
	Type    string            `json:"listen_type"`
	Payload []json.RawMessage `json:"payload"`
}

// DecodeSubmission validates the envelope without decoding the payload as one value.
func DecodeSubmission(d *json.Decoder) (Submission, error) {
	var submission Submission
	start, err := d.Token()
	if err != nil {
		return submission, err
	}
	if start != json.Delim('{') {
		return submission, errors.New("The request body must be a JSON object.")
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return submission, err
		}
		switch strings.ToLower(key.(string)) {
		case "listen_type":
			if err := d.Decode(&submission.Type); err != nil {
				return submission, err
			}
		case "payload":
			if submission.Payload != nil {
				return submission, errors.New("Supply only one payload array.")
			}
			if err := submission.readPayload(d); err != nil {
				return submission, err
			}
		default:
			// A RawMessage validates an unknown field without building an object tree.
			if err := d.Decode(new(json.RawMessage)); err != nil {
				return submission, err
			}
		}
	}
	if _, err := d.Token(); err != nil {
		return submission, err
	}
	if _, err := d.Token(); err != io.EOF {
		if err != nil {
			return submission, err
		}
		return submission, errors.New("Send exactly one submission.")
	}
	return submission, nil
}

func (s *Submission) readPayload(d *json.Decoder) error {
	start, err := d.Token()
	if err != nil {
		return err
	}
	if start != json.Delim('[') {
		return errors.New("The payload must be an array.")
	}
	s.Payload = []json.RawMessage{}
	for d.More() {
		if len(s.Payload) == maxListens {
			return errors.New("The payload cannot contain more than 1000 listens.")
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return err
		}
		if len(raw) > maxListenBytes {
			return fmt.Errorf("Listen %d exceeds the size limit.", len(s.Payload)+1)
		}
		s.Payload = append(s.Payload, raw)
	}
	_, err = d.Token()
	return err
}

type item struct {
	ListenedAt    json.RawMessage `json:"listened_at"`
	TrackMetadata json.RawMessage `json:"track_metadata"`
}

type metadata struct {
	ArtistName string         `json:"artist_name"`
	TrackName  string         `json:"track_name"`
	Release    string         `json:"release_name"`
	Info       additionalInfo `json:"additional_info"`
}

type additionalInfo struct {
	Artists          []string `json:"artist_names"`
	AlbumArtists     []string `json:"release_artist_names"`
	RecordingMBID    string   `json:"recording_mbid"`
	RecordingMSID    string   `json:"recording_msid"`
	ReleaseMBID      string   `json:"release_mbid"`
	Duration         *int64   `json:"duration"`
	DurationMS       *int64   `json:"duration_ms"`
	DurationPlayed   *int64   `json:"duration_played"`
	DurationPlayedMS *int64   `json:"duration_played_ms"`
}

type Listen struct {
	store.ListenBrainzListen
	RecordingMSID string
}

func (s Submission) Listens() ([]Listen, error) {
	switch s.Type {
	case "single", "playing_now":
		if len(s.Payload) != 1 {
			return nil, errors.New("The payload must contain exactly one listen.")
		}
	case "import":
		if len(s.Payload) == 0 || len(s.Payload) > maxListens {
			return nil, errors.New("An import must contain between 1 and 1000 listens.")
		}
	default:
		return nil, errors.New("listen_type must be single, import, or playing_now.")
	}
	result := make([]Listen, 0, len(s.Payload))
	for i, raw := range s.Payload {
		value, err := parseListen(raw, s.Type == "playing_now")
		if err != nil {
			return nil, fmt.Errorf("Listen %d: %s", i+1, err)
		}
		result = append(result, value)
	}
	return result, nil
}

var maxListenedAt = time.Date(9999, 12, 30, 23, 59, 59, 0, time.UTC).Unix()

func parseListen(raw json.RawMessage, playingNow bool) (Listen, error) {
	var entry item
	var m metadata
	if json.Unmarshal(raw, &entry) != nil || json.Unmarshal(entry.TrackMetadata, &m) != nil {
		return Listen{}, errors.New("track_metadata is required.")
	}
	var timestamp int64
	if playingNow {
		if len(entry.ListenedAt) != 0 {
			return Listen{}, errors.New("Omit listened_at for playing_now.")
		}
	} else if json.Unmarshal(entry.ListenedAt, &timestamp) != nil || timestamp < 1 || timestamp > maxListenedAt {
		return Listen{}, errors.New("listened_at must be a valid Unix timestamp in seconds.")
	}
	title, artist := strings.TrimSpace(m.TrackName), strings.TrimSpace(m.ArtistName)
	if title == "" || artist == "" {
		return Listen{}, errors.New("track_name and artist_name are required.")
	}
	artists := credits(m.Info.Artists)
	if len(artists) == 0 {
		artists = []string{artist}
	}
	var album *string
	if name := strings.TrimSpace(m.Release); name != "" {
		album = &name
	}

	length, err := duration(m.Info.Duration, m.Info.DurationMS)
	if err != nil {
		return Listen{}, err
	}
	if length != nil && *length == 0 {
		length = nil
	}
	played, err := duration(m.Info.DurationPlayed, m.Info.DurationPlayedMS)
	if err != nil {
		return Listen{}, err
	}

	// Hash the recording independently of mutable submission and duration fields.
	fallback, _ := json.Marshal([]any{title, artists, album})
	key := string(fallback)
	if id := mbid(m.Info.RecordingMBID); id != "" {
		key = "mbid:" + id
	}
	msid := mbid(m.Info.RecordingMSID)
	if msid == "" {
		msid = localMSID(key)
	}
	return Listen{RecordingMSID: msid, ListenBrainzListen: store.ListenBrainzListen{
		ListenInput: store.ListenInput{PlayedAtUnix: timestamp, Title: title, Artists: artists, Album: album,
			AlbumArtists: credits(m.Info.AlbumArtists), ReleaseMBID: mbid(m.Info.ReleaseMBID)},
		RecordingKey: key, PlayedMS: played, TrackLengthMS: length, Metadata: entry.TrackMetadata,
	}}, nil
}

func credits(raw []string) []string {
	result := make([]string, 0, len(raw))
	for _, name := range raw {
		if name = strings.TrimSpace(name); name != "" {
			result = append(result, name)
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}

func mbid(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if store.ValidMBID(id) {
		return id
	}
	return ""
}

func duration(seconds, ms *int64) (*int64, error) {
	if (seconds != nil && (*seconds < 0 || *seconds > maxDurationMS/1000)) ||
		(ms != nil && (*ms < 0 || *ms > maxDurationMS)) {
		return nil, errors.New("Duration is outside the supported range.")
	}
	if ms != nil || seconds == nil {
		return ms, nil
	}
	value := *seconds * 1000
	return &value, nil
}

func localMSID(key string) string {
	sum := sha256.Sum256([]byte("viewer:recording\x00" + key))
	sum[6] = sum[6]&0x0f | 0x80 // UUID version 8, custom deterministic identifier.
	sum[8] = sum[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func (l Listen) PlayingNowExpiry(now time.Time) time.Time {
	lifetime := 5 * time.Minute
	if l.TrackLengthMS != nil {
		lifetime = max(time.Second, time.Duration(*l.TrackLengthMS)*time.Millisecond)
	}
	return now.Add(lifetime)
}
