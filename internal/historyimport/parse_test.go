package historyimport

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestLastFMExportFormats(t *testing.T) {
	want := time.Date(2025, 1, 9, 22, 17, 0, 0, time.UTC).Unix()
	for _, input := range []string{
		`"Relay, North","Night Index","Signal, 04","09 Jan 2025, 22:17"`,
		"\ufefftrack,timestamp,artist,album\r\n\"Signal, 04\",2025-01-09T22:17:00Z,\"Relay, North\",Night Index\r\n",
		"artist,album,track,uts\n\"Relay, North\",Night Index,\"Signal, 04\",1736461020\n",
	} {
		batch, err := Parse("lastfm", strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		row := batch.Files[0][0]
		if batch.Service != "lastfm" || row.PlayedAtUnix != want || row.Title != "Signal, 04" ||
			row.Artists[0] != "Relay, North" || row.Album == nil || *row.Album != "Night Index" || row.DurationSeconds != nil {
			t.Fatalf("incorrect Last.fm row: %+v", row)
		}
	}
}

func TestSpotifyArchiveImportsBothJSONLayouts(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for name, contents := range map[string]string{
		"Spotify/StreamingHistory_music_0.json": `[{"endTime":"2025-01-09 22:17","artistName":"Northern Relay","trackName":"Signal","msPlayed":31500}]`,
		"Spotify/Streaming_History_Audio_2025_0.json": `[
			{"ts":"2025-01-10T01:00:17Z","master_metadata_album_artist_name":"Paper Current","master_metadata_track_name":"Still Water","master_metadata_album_album_name":"Soft Focus","ms_played":55000},
			{"ts":"2025-01-10T01:10:00Z","master_metadata_track_name":null,"episode_name":"Synthetic Podcast","ms_played":1000},
			{"ts":"2025-01-10T01:20:00Z","master_metadata_track_name":"Skipped Track","master_metadata_album_artist_name":"Paper Current","ms_played":0}
		]`,
		"Spotify/StreamingHistory_podcast_0.json": "excluded",
		"Spotify/Userdata.json":                   "excluded",
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	batch, err := Parse("spotify_zip", &archive)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Service != "spotify" || batch.Skipped != 2 || len(batch.Files) != 2 {
		t.Fatalf("incorrect archive counts: %+v", batch)
	}
	for _, file := range batch.Files {
		if len(file) != 1 {
			t.Fatalf("incorrect file contents: %+v", file)
		}
		row := file[0]
		switch row.Title {
		case "Signal":
			if row.Album != nil || *row.DurationSeconds != 31 {
				t.Fatalf("incorrect standard Spotify row: %+v", row)
			}
		case "Still Water":
			if row.Album == nil || *row.Album != "Soft Focus" || *row.DurationSeconds != 55 {
				t.Fatalf("incorrect extended Spotify row: %+v", row)
			}
		default:
			t.Fatalf("unexpected Spotify row: %+v", row)
		}
	}
}
