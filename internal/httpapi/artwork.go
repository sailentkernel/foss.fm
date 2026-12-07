package httpapi

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sailentkernel/navidrome-viewer/internal/artwork"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

var artworkKey = regexp.MustCompile(`^[a-f0-9]{64}$`)

type artworkItem struct {
	Key           string  `json:"key"`
	Mode          string  `json:"mode"`
	State         string  `json:"state"`
	ImageURL      *string `json:"image_url"`
	Credit        string  `json:"credit"`
	License       string  `json:"license"`
	LicenseURL    string  `json:"license_url"`
	SourceURL     string  `json:"source_url"`
	MusicBrainzID string  `json:"musicbrainz_id"`
}

func (a api) wireArtwork(values map[string]store.Artwork, online bool, now int64) map[string]artworkItem {
	result := make(map[string]artworkItem, len(values))
	for id, value := range values {
		item := artworkItem{Key: value.Key, Mode: value.Mode, State: value.State,
			Credit: value.Credit, License: value.License, LicenseURL: value.LicenseURL,
			SourceURL: value.SourceURL, MusicBrainzID: value.PinnedMBID}
		switch {
		case value.HasImage:
			query := url.Values{"source_id": {a.source.ID}, "key": {value.Key}, "revision": {strconv.FormatInt(value.Revision, 10)}}
			src := "/api/v1/artwork/image?" + query.Encode()
			item.ImageURL = &src
		case value.Mode == "hidden":
			item.State = "hidden"
		case !online:
			item.State = "disabled"
		case item.State == "missing" && value.NextAttempt != nil && *value.NextAttempt <= now:
			item.State = "pending"
		}
		result[id] = item
	}
	return result
}

func (a api) lookupArtwork(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		SourceID string   `json:"source_id"`
		AlbumIDs []string `json:"album_listen_ids"`
		Artists  []string `json:"artists"`
	}
	if !readJSON(w, r, 128<<10, &input) || !a.checkArtworkSource(w, input.SourceID) {
		return
	}
	if len(input.AlbumIDs) > 100 || len(input.Artists) > 50 ||
		slices.ContainsFunc(input.AlbumIDs, func(id string) bool { return !viewerID.MatchString(id) }) ||
		slices.ContainsFunc(input.Artists, func(name string) bool { return strings.TrimSpace(name) == "" }) {
		invalidQuery(w, "Select up to 100 listens and 50 artists for artwork.")
		return
	}
	now := a.now().Unix()
	settings, err := a.accounts.Store.Settings(r.Context())
	if err != nil {
		artworkUnavailable(w, "read_settings", err)
		return
	}
	online := settings.OnlineArtwork && !settings.ArtworkPaused
	batch, err := a.source.DB.LookupArtwork(r.Context(), input.AlbumIDs, input.Artists, now, online)
	if err != nil {
		artworkUnavailable(w, "read_artwork", err)
		return
	}
	if batch.QueueError != nil && len(batch.Albums)+len(batch.Artists) == 0 {
		artworkUnavailable(w, "queue_artwork", batch.QueueError)
		return
	}
	var due *int64
	for _, items := range []map[string]store.Artwork{batch.Albums, batch.Artists} {
		for _, item := range items {
			if item.NextAttempt != nil && (due == nil || *item.NextAttempt < *due) {
				due = item.NextAttempt
			}
		}
	}
	if due != nil && online {
		a.nudgeArtwork(r, *due)
	}
	writeJSON(w, http.StatusOK, struct {
		Albums     map[string]artworkItem `json:"albums"`
		Artists    map[string]artworkItem `json:"artists"`
		QueueIssue string                 `json:"queue_issue,omitempty"`
	}{a.wireArtwork(batch.Albums, online, now), a.wireArtwork(batch.Artists, online, now),
		store.StorageFailure(batch.QueueError)})
}

func artworkUnavailable(w http.ResponseWriter, operation string, err error) {
	code := store.StorageFailure(err)
	slog.Warn("artwork request failed", "operation", operation, "code", code, "error", err)
	if response, ok := w.(*requestResponse); ok {
		response.operation = operation
	}
	switch code {
	case "storage_limit":
		writeError(w, http.StatusInsufficientStorage, code, "The server is out of room for new artwork. Saved artwork is still available.")
	case "store_busy":
		writeError(w, http.StatusServiceUnavailable, code, "The artwork store is busy. Retry in a moment.")
	default:
		unavailable(w)
	}
}

func (a api) checkArtworkSource(w http.ResponseWriter, sourceID string) bool {
	if a.source == nil || a.source.ID != sourceID {
		writeError(w, http.StatusConflict, "source_changed", "The listening source has changed. Reload foss.fm to edit its artwork.")
		return false
	}
	return true
}

func (a api) overrideArtwork(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if a.accounts != nil {
		if !trySlot(w, a.protection.uploads) {
			return
		}
		defer func() { <-a.protection.uploads }()
	}
	var input struct {
		SourceID      string `json:"source_id"`
		Key           string `json:"key"`
		Action        string `json:"action"`
		MusicBrainzID string `json:"musicbrainz_id"`
		Image         []byte `json:"image_base64"`
	}
	if !readJSON(w, r, 3<<20, &input) || !a.checkArtworkSource(w, input.SourceID) {
		return
	}
	if !artworkKey.MatchString(input.Key) {
		invalidQuery(w, "Select an artwork item.")
		return
	}
	var mime, pin string
	mode := "auto"
	switch input.Action {
	case "upload":
		mime = artwork.ImageMIME(input.Image)
		if mime == "" {
			invalidQuery(w, "Choose a valid JPEG or PNG image up to 2 MiB and 16 megapixels.")
			return
		}
		mode = "local"
	case "hide":
		mode = "hidden"
	case "pin":
		pin = strings.ToLower(strings.TrimSpace(input.MusicBrainzID))
		if !store.ValidMBID(pin) {
			invalidQuery(w, "Enter a valid MusicBrainz ID.")
			return
		}
	case "reset":
	default:
		invalidQuery(w, "Choose an artwork action.")
		return
	}
	if mode != "local" {
		input.Image = nil
	}
	updated, err := a.source.DB.OverrideArtwork(r.Context(), input.Key, mode, pin, mime, input.Image, a.now().Unix())
	if err != nil {
		artworkUnavailable(w, "save_override", err)
		return
	}
	if !updated {
		writeError(w, http.StatusNotFound, "not_found", "The artwork item was not found.")
		return
	}
	a.nudgeArtwork(r, a.now().Unix())
	w.WriteHeader(http.StatusNoContent)
}

func (a api) artworkImage(w http.ResponseWriter, r *http.Request, query url.Values) {
	key, sourceID := query.Get("key"), query.Get("source_id")
	revision, err := strconv.ParseInt(query.Get("revision"), 10, 64)
	if err != nil || revision < 0 || !artworkKey.MatchString(key) || !artworkKey.MatchString(sourceID) {
		invalidQuery(w, "The artwork image reference is invalid.")
		return
	}
	if a.source == nil || a.source.ID != sourceID {
		writeError(w, http.StatusNotFound, "not_found", "The artwork image was not found.")
		return
	}
	image, mime, err := a.source.DB.ArtworkImage(r.Context(), key, revision)
	if err != nil {
		artworkUnavailable(w, "read_image", err)
		return
	}
	if image == nil {
		writeError(w, http.StatusNotFound, "not_found", "The artwork image was not found.")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(image)
}

func (a api) nudgeArtwork(r *http.Request, due int64) {
	if changed, err := a.accounts.Store.NudgeArtwork(r.Context(), a.profile.ID, due, a.now().Unix()); err == nil && changed {
		a.accounts.WakeArtwork()
	}
}
