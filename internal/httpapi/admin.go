package httpapi

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
)

func (a api) adminAccounts(w http.ResponseWriter, r *http.Request, query url.Values) {
	after, prefix := query.Get("after"), accounts.NormalizeUsername(query.Get("prefix"))
	if (after != "" && !accounts.ValidUsername(after)) || len(prefix) > 32 {
		invalidQuery(w, "Send a valid account cursor and a username prefix of up to 32 characters.")
		return
	}
	items, err := a.accounts.Store.List(r.Context(), after, prefix)
	if err != nil {
		unavailable(w)
		return
	}
	var next *string
	if len(items) > accounts.PageSize {
		items = items[:accounts.PageSize]
		next = &items[len(items)-1].Username
	}
	writeJSON(w, http.StatusOK, struct {
		Items []accounts.AccountSummary `json:"items"`
		Next  *string                   `json:"next_cursor"`
	}{items, next})
}

func (a api) adminBan(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		Username string `json:"username"`
		Banned   *bool  `json:"banned"`
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	name := accounts.NormalizeUsername(input.Username)
	if !accounts.ValidUsername(name) || input.Banned == nil {
		invalidQuery(w, "Send a valid username and the desired ban status.")
		return
	}
	account, err := a.accounts.Store.SetBan(r.Context(), a.profile.Username, name, *input.Banned, a.now())
	switch {
	case errors.Is(err, accounts.ErrNoAccount):
		writeError(w, http.StatusNotFound, "not_found", "The account was not found.")
	case errors.Is(err, accounts.ErrProtectedAdmin):
		writeError(w, http.StatusConflict, "protected_account", "Administrator accounts are managed through the server environment.")
	case err != nil:
		unavailable(w)
	default:
		writeJSON(w, http.StatusOK, account)
	}
}

func (a api) adminDeleteAccount(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		Confirmation string `json:"confirmation"`
		Username     string `json:"username"`
	}
	if readJSON(w, r, 1024, &input) {
		a.deleteAccount(w, r, accounts.NormalizeUsername(input.Username), input.Confirmation, "")
	}
}

func (a api) deleteOwnAccount(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		Confirmation string `json:"confirmation"`
	}
	if readJSON(w, r, 1024, &input) {
		a.deleteAccount(w, r, a.profile.Username, input.Confirmation, a.profile.ID)
	}
}

func (a api) deleteAccount(w http.ResponseWriter, r *http.Request, name, confirmation, selfID string) {
	if !accounts.ValidUsername(name) || confirmation != name {
		invalidQuery(w, "Type the account username to confirm deletion.")
		return
	}
	err := a.accounts.DeleteAccount(r.Context(), a.profile.Username, name, selfID, a.now())
	switch {
	case errors.Is(err, accounts.ErrNoAccount):
		writeError(w, http.StatusNotFound, "not_found", "The account was not found.")
	case errors.Is(err, accounts.ErrProtectedAdmin):
		writeError(w, http.StatusConflict, "protected_account", "Administrator accounts are managed through the server environment.")
	case err != nil:
		unavailable(w)
	default:
		if selfID != "" {
			a.sessionCookie(w, "", a.now())
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a api) adminLogs(w http.ResponseWriter, r *http.Request, query url.Values) {
	before := int64(math.MaxInt64)
	if raw := query.Get("before"); raw != "" {
		cursor, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || cursor < 1 || strings.HasPrefix(raw, "+") {
			invalidQuery(w, "Send a valid log cursor.")
			return
		}
		before = cursor
	}
	items, err := a.accounts.Store.Logs(r.Context(), before)
	if err != nil {
		unavailable(w)
		return
	}
	var next *string
	if len(items) > accounts.PageSize {
		items = items[:accounts.PageSize]
		cursor := strconv.FormatInt(items[len(items)-1].ID, 10)
		next = &cursor
	}
	writeJSON(w, http.StatusOK, struct {
		Items []accounts.Event `json:"items"`
		Next  *string          `json:"next_cursor"`
	}{items, next})
}

func (a api) adminSettings(w http.ResponseWriter, r *http.Request, _ url.Values) {
	settings, err := a.accounts.Store.Settings(r.Context())
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (a api) saveAdminSettings(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		RegistrationOpen *bool `json:"registration_open"`
		BackgroundPaused *bool `json:"background_paused"`
		OnlineArtwork    *bool `json:"online_artwork"`
		LDAPAccessChecks *bool `json:"ldap_access_checks"`
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	if input.RegistrationOpen == nil || input.BackgroundPaused == nil {
		invalidQuery(w, "Send the registration and background processing settings.")
		return
	}
	settings := accounts.ServerSettings{RegistrationOpen: *input.RegistrationOpen, BackgroundPaused: *input.BackgroundPaused, LDAPAccessChecks: input.LDAPAccessChecks}
	if input.OnlineArtwork == nil {
		current, err := a.accounts.Store.Settings(r.Context())
		if err != nil {
			unavailable(w)
			return
		}
		settings.OnlineArtwork = current.OnlineArtwork
	} else {
		settings.OnlineArtwork = *input.OnlineArtwork
	}
	if err := a.accounts.SaveServerSettings(r.Context(), a.profile.Username, settings, a.now()); err != nil {
		unavailable(w)
		return
	}
	a.adminSettings(w, r, nil)
}

func (a api) adminArtwork(w http.ResponseWriter, r *http.Request, _ url.Values) {
	status, err := a.accounts.Store.ArtworkBackfill(r.Context(), a.now().Unix())
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (a api) backfillArtwork(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct{}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	status, err := a.accounts.StartArtwork(r.Context(), a.now().Unix())
	if errors.Is(err, accounts.ErrArtworkDisabled) {
		writeError(w, http.StatusConflict, "artwork_disabled", "Enable online artwork in Server settings first.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (a api) pauseArtwork(w http.ResponseWriter, r *http.Request, _ url.Values) {
	status, err := a.accounts.PauseArtwork(r.Context(), a.now().Unix())
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, status)
}
