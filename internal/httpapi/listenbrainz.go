package httpapi

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/listenbrainz"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
	"github.com/sailentkernel/navidrome-viewer/internal/viewer"
)

func listenBrainzError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, struct {
		Code  int    `json:"code"`
		Error string `json:"error"`
	}{status, message})
}

type listenBrainzSuccess struct {
	Status        string `json:"status"`
	RecordingMSID string `json:"recording_msid,omitempty"`
}

func listenBrainzToken(r *http.Request) string {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return ""
	}
	parts := strings.Fields(headers[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Token") {
		return ""
	}
	return parts[1]
}

func (a api) serveListenBrainz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	secure := a.protection.secureTransport(r)
	securityHeaders(w, secure)
	if !secure && !a.protection.allowsListenBrainzHTTP(r) {
		listenBrainzError(w, http.StatusForbidden, "Use HTTPS to connect to the ListenBrainz receiver.")
		return
	}
	path := r.URL.Path
	user, userPath := strings.CutPrefix(path, "/1/user/")
	user, hasStatus := strings.CutSuffix(user, "/playing-now")
	playingNow := userPath && hasStatus && user != "" && !strings.Contains(user, "/")
	validate := path == "/1/validate-token"
	var method string
	switch {
	case validate, playingNow:
		method = http.MethodGet
	case path == "/1/submit-listens", path == "/1/playing-now/delete":
		method = http.MethodPost
	default:
		listenBrainzError(w, http.StatusNotFound, "The ListenBrainz route was not found.")
		return
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		listenBrainzError(w, http.StatusMethodNotAllowed, "The method is not supported for this route.")
		return
	}
	select {
	case a.protection.receiverRequests <- struct{}{}:
		defer func() { <-a.protection.receiverRequests }()
	default:
		w.Header().Set("Retry-After", "2")
		listenBrainzError(w, http.StatusServiceUnavailable, "foss.fm is busy.")
		return
	}
	token := listenBrainzToken(r)
	if validate && token == "" {
		listenBrainzError(w, http.StatusBadRequest, "Provide an Authorization: Token header.")
		return
	}
	profile, err := a.accounts.Store.ListenBrainzAccount(r.Context(), token)
	if err == nil {
		err = a.checkDirectory(r.Context(), profile)
		if errors.Is(err, accounts.ErrSession) {
			err = accounts.ErrListenBrainzToken
		}
	}
	if err != nil && !errors.Is(err, accounts.ErrListenBrainzToken) {
		listenBrainzError(w, http.StatusServiceUnavailable, "The account could not be verified.")
		return
	}
	if validate {
		response := struct {
			Code     int    `json:"code"`
			Message  string `json:"message"`
			Valid    bool   `json:"valid"`
			Username string `json:"user_name,omitempty"`
		}{Code: http.StatusOK, Message: "Token invalid."}
		if err == nil {
			response.Message, response.Valid, response.Username = "Token valid.", true, profile.Username
		}
		writeJSON(w, http.StatusOK, response)
		return
	}
	if err != nil {
		listenBrainzError(w, http.StatusUnauthorized, "Invalid authorization.")
		return
	}
	if playingNow && user != profile.Username {
		listenBrainzError(w, http.StatusForbidden, "The token is for a different account.")
		return
	}
	setRequestActor(w, profile.Username)
	switch {
	case playingNow:
		a.readPlayingNow(w, r, profile)
	case path == "/1/playing-now/delete":
		a.deletePlayingNow(w, r, profile.ID)
	default:
		a.submitListens(w, r, profile.ID)
	}
}

func (a api) submitListens(w http.ResponseWriter, r *http.Request, id string) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["return_msid"]) > 1 {
		listenBrainzError(w, http.StatusBadRequest, "The query string is invalid.")
		return
	}
	returnMSID := strings.EqualFold(query.Get("return_msid"), "true")
	if !listenBrainzJSONType(w, r) {
		return
	}
	if r.ContentLength > listenbrainz.MaxPayloadBytes {
		listenBrainzError(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
		return
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case a.protection.receiverSubmits <- struct{}{}:
		defer func() { <-a.protection.receiverSubmits }()
	case <-r.Context().Done():
		return
	case <-timer.C:
		w.Header().Set("Retry-After", "2")
		listenBrainzError(w, http.StatusServiceUnavailable, "foss.fm is busy.")
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, listenbrainz.MaxPayloadBytes))
	submission, err := listenbrainz.DecodeSubmission(decoder)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			listenBrainzError(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
		} else {
			listenBrainzError(w, http.StatusBadRequest, "The submission has invalid JSON or exceeds the per-listen or batch limit.")
		}
		return
	}
	listens, err := submission.Listens()
	if err != nil {
		listenBrainzError(w, http.StatusBadRequest, err.Error())
		return
	}
	v, release, ok := a.listenBrainzViewer(w, r, id)
	if !ok {
		return
	}
	defer release()
	source, unpin := v.Active()
	defer unpin()

	response := listenBrainzSuccess{Status: "ok"}
	now := a.now()
	if submission.Type == "playing_now" {
		entry := listens[0]
		err = source.DB.SetPlayingNow(r.Context(), entry.Metadata, entry.PlayingNowExpiry(now))
		if returnMSID {
			response.RecordingMSID = entry.RecordingMSID
		}
	} else {
		rows := make([]store.ListenBrainzListen, 0, len(listens))
		for _, entry := range listens {
			rows = append(rows, entry.ListenBrainzListen)
		}
		err = source.DB.SubmitListens(r.Context(), rows, now)
	}
	if errors.Is(err, store.ErrStorageLimit) {
		listenBrainzError(w, http.StatusInsufficientStorage, historyStorageMessage)
		return
	}
	if err != nil {
		listenBrainzError(w, http.StatusServiceUnavailable, "The local history store is unavailable.")
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func listenBrainzJSONType(w http.ResponseWriter, r *http.Request) bool {
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
		listenBrainzError(w, http.StatusBadRequest, "Send a JSON request body.")
		return false
	}
	return true
}

func readListenBrainzDelete(w http.ResponseWriter, r *http.Request, into any) bool {
	if r.ContentLength == 0 {
		return true
	}
	if !listenBrainzJSONType(w, r) {
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	err := decoder.Decode(into)
	if err == nil {
		_, err = decoder.Token()
		if err == io.EOF {
			return true
		}
	} else if err == io.EOF {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		listenBrainzError(w, http.StatusRequestEntityTooLarge, "The request body is too large.")
	} else {
		listenBrainzError(w, http.StatusBadRequest, "The JSON request body is invalid.")
	}
	return false
}

func (a api) listenBrainzViewer(w http.ResponseWriter, r *http.Request, id string) (*viewer.Viewer, func(), bool) {
	v, release, err := a.accounts.Acquire(r.Context(), id)
	if err != nil {
		if r.URL.Path == "/1/submit-listens" && errors.Is(err, store.ErrStorageLimit) {
			listenBrainzError(w, http.StatusInsufficientStorage, historyStorageMessage)
			return nil, nil, false
		}
		listenBrainzError(w, http.StatusServiceUnavailable, "The local history store is unavailable.")
		return nil, nil, false
	}
	return v, release, true
}

func (a api) readPlayingNow(w http.ResponseWriter, r *http.Request, profile accounts.Profile) {
	v, release, ok := a.listenBrainzViewer(w, r, profile.ID)
	if !ok {
		return
	}
	defer release()
	source, unpin := v.Active()
	defer unpin()
	value, err := source.DB.PlayingNow(r.Context(), a.now())
	if err != nil {
		listenBrainzError(w, http.StatusServiceUnavailable, "The local history store is unavailable.")
		return
	}
	type currentListen struct {
		Metadata json.RawMessage `json:"track_metadata"`
	}
	items := []currentListen{}
	if value != nil {
		items = append(items, currentListen{value})
	}
	writeJSON(w, http.StatusOK, map[string]any{"payload": map[string]any{
		"user_id": profile.Username, "playing_now": true, "count": len(items), "listens": items,
	}})
}

func (a api) deletePlayingNow(w http.ResponseWriter, r *http.Request, id string) {
	var input struct {
		Client string `json:"client"`
	}
	if !readListenBrainzDelete(w, r, &input) {
		return
	}
	v, release, ok := a.listenBrainzViewer(w, r, id)
	if !ok {
		return
	}
	defer release()
	source, unpin := v.Active()
	defer unpin()
	cleared, err := source.DB.ClearPlayingNow(r.Context(), a.now(), input.Client)
	if err != nil {
		listenBrainzError(w, http.StatusServiceUnavailable, "The local history store is unavailable.")
		return
	}
	if !cleared {
		listenBrainzError(w, http.StatusNotFound, "The current listen was submitted by another client.")
		return
	}
	writeJSON(w, http.StatusOK, listenBrainzSuccess{Status: "ok"})
}

func (a api) rotateListenBrainzToken(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if !a.limit(w, r, accounts.Limit{Key: "listenbrainz_token:" + a.profile.ID, Window: time.Minute, Max: 10}) {
		return
	}
	token, err := a.accounts.Store.RotateListenBrainzToken(r.Context(), a.profile.ID, a.now())
	if errors.Is(err, accounts.ErrListenBrainzToken) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to foss.fm to manage your token.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Token string `json:"token"`
	}{token})
}

func (a api) revokeListenBrainzToken(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if err := a.accounts.Store.RevokeListenBrainzToken(r.Context(), a.profile.ID); err != nil {
		unavailable(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a api) listenBrainzTokenStatus(w http.ResponseWriter, r *http.Request, _ url.Values) {
	active, err := a.accounts.Store.HasListenBrainzToken(r.Context(), a.profile.ID)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Active bool `json:"active"`
	}{active})
}

func (a api) listListenBrainzKeys(w http.ResponseWriter, r *http.Request, _ url.Values) {
	keys, err := a.accounts.Store.ListListenBrainzKeys(r.Context(), a.profile.ID)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

func (a api) createListenBrainzKey(w http.ResponseWriter, r *http.Request, _ url.Values) {
	if !a.limit(w, r, accounts.Limit{Key: "listenbrainz_token:" + a.profile.ID, Window: time.Minute, Max: 10}) {
		return
	}
	key, err := a.accounts.Store.CreateListenBrainzKey(r.Context(), a.profile.ID, a.now())
	if errors.Is(err, accounts.ErrListenBrainzToken) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to foss.fm to manage your token.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusCreated, key)
}

func (a api) revealListenBrainzKey(w http.ResponseWriter, r *http.Request, query url.Values) {
	id := listenBrainzKeyID(w, query)
	if id == "" {
		return
	}
	token, err := a.accounts.Store.RevealListenBrainzKey(r.Context(), a.profile.ID, id)
	switch {
	case errors.Is(err, accounts.ErrListenBrainzToken):
		writeError(w, http.StatusNotFound, "not_found", "The API key was not found.")
	case errors.Is(err, accounts.ErrLegacyListenBrainzToken):
		writeError(w, http.StatusConflict, "legacy_key", "This API key was generated before key reveal was available.")
	case err != nil:
		writeError(w, http.StatusServiceUnavailable, "key_unavailable", "foss.fm could not read this API key.")
	default:
		writeJSON(w, http.StatusOK, struct {
			Token string `json:"token"`
		}{token})
	}
}

func (a api) deleteListenBrainzKey(w http.ResponseWriter, r *http.Request, query url.Values) {
	id := listenBrainzKeyID(w, query)
	if id == "" {
		return
	}
	if err := a.accounts.Store.DeleteListenBrainzKey(r.Context(), a.profile.ID, id); err != nil {
		unavailable(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func listenBrainzKeyID(w http.ResponseWriter, query url.Values) string {
	id := query.Get("id")
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 16 {
		invalidQuery(w, "A valid API key ID is required.")
		return ""
	}
	return id
}
