package httpapi

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/config"
)

func setupConfig(t *testing.T) config.Config {
	return config.Config{DatabasePath: filepath.Join(t.TempDir(), "viewer.db")}
}

func TestEmptyLocalDashboardAndArtworkOverrides(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	_, h := accountHandler(t, &now)
	cookie := cookieFrom(t, accountRequest(t, h, "POST", "/auth/register", credentialsFor("listener"), nil, nil, 201))
	settings := accountRequest(t, h, "GET", "/settings", nil, cookie, nil, 200)
	if got := decode[settingsResponse](t, settings); got.SourceID == "" || got.ListenBrainzURL != testOrigin+"/1/" {
		t.Fatalf("unexpected empty account settings: %+v", got)
	}
	empty := accountRequest(t, h, "GET", "/listens/recent", nil, cookie, nil, 200)
	if len(decode[listenPage](t, empty).Items) != 0 {
		t.Fatal(empty.Body.String())
	}

	token := issueListenBrainzToken(t, h, cookie)
	listenBrainzRequest(t, h, "POST", "/1/submit-listens", token,
		listenSubmission("single", navidromeListen(now.Unix(), "Synthetic Track", nil)), 200)
	rows := decode[listenPage](t, accountRequest(t, h, "GET", "/listens/recent", nil, cookie, nil, 200))
	sourceID := decode[settingsResponse](t, settings).SourceID
	lookup := map[string]any{"source_id": sourceID, "album_listen_ids": []string{rows.Items[0].ID}}
	readArtwork := func() artworkItem {
		t.Helper()
		response := accountRequest(t, h, "POST", "/artwork/lookup", lookup, cookie, nil, 200)
		return decode[struct{ Albums map[string]artworkItem }](t, response).Albums[rows.Items[0].ID]
	}
	initial := readArtwork()
	if initial.Key == "" || initial.State != "disabled" || initial.ImageURL != nil {
		t.Fatalf("unexpected initial artwork: %+v", initial)
	}
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	accountRequest(t, h, "PUT", "/artwork/override", map[string]any{
		"source_id": sourceID, "key": initial.Key, "action": "upload", "image_base64": pixels.Bytes(),
	}, cookie, nil, 204)
	item := readArtwork()
	if item.ImageURL == nil || item.Mode != "local" {
		t.Fatalf("uploaded image unavailable: %+v", item)
	}
	imageResponse := accountRequest(t, h, "GET", strings.TrimPrefix(*item.ImageURL, "/api/v1"), nil, cookie, nil, 200)
	if imageResponse.Header().Get("Content-Type") != "image/png" || !bytes.Equal(imageResponse.Body.Bytes(), pixels.Bytes()) {
		t.Fatal("saved artwork differs from the uploaded image")
	}
}
