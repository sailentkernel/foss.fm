package httpapi

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (a api) updateListen(w http.ResponseWriter, r *http.Request, query url.Values) {
	id := query.Get("id")
	if !viewerID.MatchString(id) {
		invalidQuery(w, "The listen ID is invalid.")
		return
	}
	var body struct {
		PlayedAt           string   `json:"played_at"`
		Title              string   `json:"title"`
		Artists            []string `json:"artists"`
		Album              *string  `json:"album"`
		AlbumArtists       []string `json:"album_artists"`
		DurationSeconds    *int64   `json:"duration_seconds"`
		TrackLengthSeconds *int64   `json:"track_length_seconds"`
	}
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	played, err := time.Parse(time.RFC3339, body.PlayedAt)
	// Coverage ends at the next UTC midnight, which must also be representable.
	if err != nil || !calendar.ValidYear(played.UTC()) || !calendar.ValidYear(played.UTC().AddDate(0, 0, 1)) || played.Nanosecond() != 0 {
		invalidQuery(w, "Enter a valid played time with whole seconds and a UTC offset.")
		return
	}
	title := strings.TrimSpace(body.Title)
	artists := normalizeListenCredits(body.Artists)
	if title == "" || len(artists) == 0 {
		invalidQuery(w, "Enter a track title and at least one artist.")
		return
	}
	var album *string
	if body.Album != nil {
		if name := strings.TrimSpace(*body.Album); name != "" {
			album = &name
		}
	}
	albumArtists := normalizeListenCredits(body.AlbumArtists)
	if album == nil {
		albumArtists = nil
	}
	if (body.DurationSeconds != nil && *body.DurationSeconds < 0) || (body.TrackLengthSeconds != nil && *body.TrackLengthSeconds < 1) {
		invalidQuery(w, "Use a nonnegative listening duration and a positive track length, in whole seconds.")
		return
	}
	row, err := a.source.DB.UpdateListen(r.Context(), id, store.ListenInput{
		PlayedAtUnix: played.Unix(), Title: title, Artists: artists, Album: album, AlbumArtists: albumArtists,
		DurationSeconds: body.DurationSeconds, TrackLengthSeconds: body.TrackLengthSeconds,
	}, a.now())
	if err != nil {
		listenWriteError(w, err)
		return
	}
	_ = a.accounts.Store.RefreshArtworkAfterEdit(r.Context(), a.profile.ID, a.now().Unix())
	writeJSON(w, http.StatusOK, wireListen(row))
}

func normalizeListenCredits(credits []string) []string {
	for i := range credits {
		credits[i] = strings.TrimSpace(credits[i])
	}
	credits = slices.DeleteFunc(credits, func(name string) bool { return name == "" })
	slices.Sort(credits)
	return slices.Compact(credits)
}

func (a api) deleteListen(w http.ResponseWriter, r *http.Request, query url.Values) {
	id := query.Get("id")
	if !viewerID.MatchString(id) {
		invalidQuery(w, "The listen ID is invalid.")
		return
	}
	if err := a.source.DB.DeleteListen(r.Context(), id, a.now()); err != nil {
		listenWriteError(w, err)
		return
	}
	_ = a.accounts.Store.RefreshArtworkAfterEdit(r.Context(), a.profile.ID, a.now().Unix())
	w.WriteHeader(http.StatusNoContent)
}

func listenWriteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "listen_not_found", "This play no longer exists in your listening history.")
	case errors.Is(err, store.ErrStorageLimit):
		writeError(w, http.StatusInsufficientStorage, "storage_limit", historyStorageMessage)
	default:
		unavailable(w)
	}
}

func (a api) exportHistory(w http.ResponseWriter, r *http.Request, query url.Values) {
	format := query.Get("format")
	if format != "csv" && format != "json" {
		invalidQuery(w, "Choose csv or json as the export format.")
		return
	}
	var params store.ListenQuery
	if _, err := applyHistoryFilters(&params, query, a.now()); err != nil {
		invalidQuery(w, err.Error())
		return
	}

	deadline := time.Now().Add(90 * time.Second)
	_ = http.NewResponseController(w).SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()

	contentType := "application/json"
	if format == "csv" {
		contentType = "text/csv; charset=utf-8"
	}
	csvWriter := csv.NewWriter(w)
	jsonEncoder := json.NewEncoder(w)
	started := false
	start := func() error {
		started = true
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="listening-history.%s"`, format))
		if format == "csv" {
			return csvWriter.Write([]string{"id", "played_at", "title", "artists", "album", "album_artists", "release_mbid", "duration_seconds", "track_length_seconds"})
		}
		_, err := io.WriteString(w, "[\n")
		return err
	}
	_, err := a.source.DB.WalkListens(ctx, params, func(row store.Listen) error {
		if !started {
			if err := start(); err != nil {
				return err
			}
		} else if format == "json" {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		item := wireListen(row)
		if format == "csv" {
			return csvWriter.Write(historyCSVRecord(item))
		}
		return jsonEncoder.Encode(item)
	})
	if err != nil && !started {
		unavailable(w)
		return
	}
	if err == nil && !started {
		err = start()
	}
	if err == nil {
		if format == "csv" {
			csvWriter.Flush()
			err = csvWriter.Error()
		} else {
			_, err = io.WriteString(w, "]\n")
		}
	}
	if err != nil {
		// Interrupt the download so a partial file cannot look complete.
		panic(http.ErrAbortHandler)
	}
}

func historyCSVRecord(item listen) []string {
	artists, _ := json.Marshal(item.Artists)
	albumArtists, _ := json.Marshal(item.AlbumArtists)
	var album string
	if item.Album != nil {
		album = spreadsheetText(*item.Album)
	}
	return []string{item.ID, item.PlayedAt, spreadsheetText(item.Title), string(artists), album,
		string(albumArtists), item.ReleaseMBID, optionalSeconds(item.DurationSeconds), optionalSeconds(item.TrackLengthSeconds)}
}

func spreadsheetText(value string) string {
	first, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(value, unicode.IsSpace))
	if strings.ContainsRune("=+-@＝＋－＠", first) || (value != "" && strings.ContainsRune("\t\r\n", rune(value[0]))) {
		return "'" + value
	}
	return value
}

func optionalSeconds(value *int64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatInt(*value, 10)
}
