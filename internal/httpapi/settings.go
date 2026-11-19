package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type settingsResponse struct {
	SourceID        string `json:"source_id"`
	Timezone        string `json:"timezone"`
	OnlineArtwork   bool   `json:"online_artwork"`
	ListenBrainzURL string `json:"listenbrainz_url"`
}

func (a api) getSettings(w http.ResponseWriter, r *http.Request, _ url.Values) {
	source, release := a.viewer.Active()
	defer release()
	writeJSON(w, http.StatusOK, settingsResponse{
		SourceID: source.ID, Timezone: source.Settings.Timezone, OnlineArtwork: source.Settings.OnlineArtwork,
		ListenBrainzURL: a.protection.originFor(r) + "/1/",
	})
}

type settingsInput struct {
	Timezone      string `json:"timezone"`
	OnlineArtwork bool   `json:"online_artwork"`
}

func (a api) saveSettings(w http.ResponseWriter, r *http.Request, query url.Values) {
	var input settingsInput
	if !readJSON(w, r, 8192, &input) {
		return
	}
	zone, err := calendar.LoadSourceZone(strings.TrimSpace(input.Timezone))
	if err != nil {
		invalidQuery(w, "Enter UTC, an IANA timezone, or a fixed offset such as +02:00.")
		return
	}
	if err := a.viewer.SaveSettings(r.Context(), store.LocalSettings{Timezone: zone.String(), OnlineArtwork: input.OnlineArtwork}); err != nil {
		unavailable(w)
		return
	}
	a.getSettings(w, r, query)
}
