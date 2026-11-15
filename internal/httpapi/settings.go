package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
)

type settingsResponse struct {
	viewer.Settings
	Configured          bool    `json:"configured"`
	SourceID            string  `json:"source_id"`
	SyncIntervalSeconds float64 `json:"sync_interval_seconds"`
}

func (a api) getSettings(w http.ResponseWriter, _ *http.Request, _ url.Values) {
	if a.viewer == nil {
		unavailable(w)
		return
	}
	settings, id := a.viewer.CurrentSettings()
	writeJSON(w, http.StatusOK, settingsResponse{settings, id != "", id, a.viewer.Interval().Seconds()})
}

func (a api) saveSettings(w http.ResponseWriter, r *http.Request, query url.Values) {
	var settings viewer.Settings
	if !readJSON(w, r, 8192, &settings) {
		return
	}
	if a.viewer == nil {
		unavailable(w)
		return
	}
	if err := a.viewer.Save(r.Context(), settings); err != nil {
		var invalid *viewer.InputError
		if errors.As(err, &invalid) {
			invalidQuery(w, invalid.Message)
		} else {
			unavailable(w)
		}
		return
	}
	a.getSettings(w, r, query)
}

func (a api) testConnection(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		URL string `json:"source_url"`
	}
	if !readJSON(w, r, 4096, &input) {
		return
	}
	if a.viewer == nil {
		unavailable(w)
		return
	}
	hasListens, err := a.viewer.TestConnection(r.Context(), input.URL)
	if err != nil {
		var invalid *viewer.InputError
		var failure *maloja.Error
		switch {
		case errors.As(err, &invalid):
			invalidQuery(w, invalid.Message)
		case errors.As(err, &failure):
			status := http.StatusBadGateway
			if failure.Code == "upstream_not_ready" {
				status = http.StatusServiceUnavailable
			}
			writeError(w, status, failure.Code, syncMessages[failure.Code])
		default:
			writeError(w, http.StatusBadGateway, "upstream_unavailable", syncMessages["upstream_unavailable"])
		}
		return
	}
	writeJSON(w, http.StatusOK, struct {
		HasScrobbles bool `json:"has_scrobbles"`
	}{hasListens})
}
