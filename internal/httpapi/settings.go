package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/accounts"

	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
)

type settingsResponse struct {
	viewer.Settings
	Configured bool   `json:"configured"`
	SourceID   string `json:"source_id"`
	SourceKind string `json:"source_kind,omitempty"`
	HasFiles   bool   `json:"has_file_history"`
	HasMaloja  bool   `json:"has_maloja_source"`
}

func currentSettings(v *viewer.Viewer) settingsResponse {
	current := v.CurrentHistory()
	return settingsResponse{current.Settings, current.ID != "", current.ID, current.Kind, current.HasFiles, current.HasMaloja}
}

func (a api) getSettings(w http.ResponseWriter, _ *http.Request, _ url.Values) {
	if a.viewer == nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, currentSettings(a.viewer))
}

type settingsInput struct {
	URL          string              `json:"source_url"`
	Timezone     string              `json:"source_timezone"`
	StartDate    *string             `json:"import_start_date"`
	OnlineArt    bool                `json:"online_artwork"`
	SyncInterval *int                `json:"sync_interval_seconds"`
	BasicAuth    *maloja.Credentials `json:"basic_auth"`
}

func (a api) saveSettings(w http.ResponseWriter, r *http.Request, query url.Values) {
	var input settingsInput
	if !readJSON(w, r, 8192, &input) {
		return
	}
	if a.viewer == nil {
		unavailable(w)
		return
	}
	settings := viewer.Settings{URL: input.URL, Timezone: input.Timezone, StartDate: input.StartDate,
		OnlineArt: input.OnlineArt, BasicAuth: input.BasicAuth}
	if input.SyncInterval != nil {
		if *input.SyncInterval < 60 || *input.SyncInterval > 86400 {
			invalidQuery(w, "Choose a sync interval between 1 minute and 24 hours.")
			return
		}
		settings.SyncIntervalSeconds = *input.SyncInterval
	}
	var err error
	if a.accounts == nil {
		err = a.viewer.Save(r.Context(), settings)
	} else {
		if !a.limit(w, r, accounts.Limit{Key: "settings:" + a.profile.ID, Window: time.Minute, Max: 12}) {
			return
		}
		err = a.accounts.SaveSettings(r.Context(), a.viewer, a.profile.ID, settings, a.now())
	}
	if err != nil {
		var invalid *viewer.InputError
		if errors.As(err, &invalid) {
			invalidQuery(w, invalid.Message)
		} else if errors.Is(err, viewer.ErrSourceBusy) {
			w.Header().Set("Retry-After", "4")
			writeError(w, http.StatusServiceUnavailable, "source_busy", "History is syncing. Try saving your settings again in a moment.")
		} else {
			unavailable(w)
		}
		return
	}
	a.getSettings(w, r, query)
}

func (a api) testConnection(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		URL       string              `json:"source_url"`
		BasicAuth *maloja.Credentials `json:"basic_auth"`
	}
	if !readJSON(w, r, 8192, &input) {
		return
	}
	if a.viewer == nil {
		unavailable(w)
		return
	}
	if a.accounts != nil {
		if !trySlot(w, a.protection.probes) {
			return
		}
		defer func() { <-a.protection.probes }()
		if !a.limit(w, r, accounts.Limit{Key: "probe:" + a.profile.ID, Window: time.Minute, Max: 8}) {
			return
		}
	}
	hasListens, err := a.viewer.TestConnection(r.Context(), input.URL, input.BasicAuth)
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
