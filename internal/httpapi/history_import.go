package httpapi

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/historyimport"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const historyStorageMessage = "foss.fm does not have enough storage for this history write."

func (a api) importHistory(w http.ResponseWriter, r *http.Request, query url.Values) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/octet-stream" {
		invalidQuery(w, "Send a Maloja SQLite backup or JSON export, Last.fm CSV, or Spotify streaming history file.")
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
	batch, err := historyimport.ParseContext(ctx, query.Get("format"), body)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			tooLarge()
		} else if errors.Is(err, historyimport.ErrSQLiteImportSize) {
			writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", err.Error())
		} else {
			invalidQuery(w, err.Error())
		}
		return
	}
	result, err := a.viewer.ImportHistory(ctx, batch.Service, batch.Files, a.now())
	if errors.Is(err, store.ErrStorageLimit) {
		writeError(w, http.StatusInsufficientStorage, "storage_limit", historyStorageMessage)
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.ImportResult
		Skipped int `json:"skipped"`
	}{result, batch.Skipped})
}
