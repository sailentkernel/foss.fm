package httpapi

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/accounts"
	"github.com/sailentkernel/maloja-viewer/internal/historyimport"
	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
)

func (a api) importHistory(w http.ResponseWriter, r *http.Request, query url.Values) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/octet-stream" {
		invalidQuery(w, "Send a Last.fm CSV or Spotify streaming history file.")
		return
	}
	tooLarge := func() {
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "Choose a file no larger than 48 MiB.")
	}
	if r.ContentLength > historyimport.MaxBytes {
		tooLarge()
		return
	}
	if !trySlot(w, a.protection.uploads) {
		return
	}
	defer func() { <-a.protection.uploads }()
	if !a.limit(w, r, accounts.Limit{Key: "history_import:" + a.profile.ID, Window: 10 * time.Minute, Max: 60}) {
		return
	}
	deadline := time.Now().Add(90 * time.Second)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	body := http.MaxBytesReader(w, r.Body, historyimport.MaxBytes)
	batch, err := historyimport.Parse(query.Get("format"), body)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			tooLarge()
		} else {
			invalidQuery(w, err.Error())
		}
		return
	}
	result, err := a.viewer.ImportHistory(ctx, batch.Service, batch.Files, a.now())
	if err != nil {
		historySourceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.ImportResult
		Skipped  int              `json:"skipped"`
		Settings settingsResponse `json:"settings"`
	}{result, batch.Skipped, currentSettings(a.viewer)})
}

func (a api) selectHistory(w http.ResponseWriter, r *http.Request, query url.Values) {
	var input struct {
		Source string `json:"source"`
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	if !a.limit(w, r, accounts.Limit{Key: "history_source:" + a.profile.ID, Window: time.Minute, Max: 20}) {
		return
	}
	if err := a.accounts.SelectHistory(r.Context(), a.viewer, a.profile.ID, input.Source, a.now()); err != nil {
		historySourceError(w, err)
		return
	}
	a.getSettings(w, r, query)
}

func historySourceError(w http.ResponseWriter, err error) {
	var invalid *viewer.InputError
	switch {
	case errors.As(err, &invalid):
		invalidQuery(w, invalid.Message)
	case errors.Is(err, viewer.ErrSourceBusy):
		w.Header().Set("Retry-After", "4")
		writeError(w, http.StatusServiceUnavailable, "source_busy", "History is busy. Try again in a moment.")
	default:
		unavailable(w)
	}
}
