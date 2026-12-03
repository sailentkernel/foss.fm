package httpapi

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type collectionPage struct {
	Tracks     [][]any `json:"tracks"`
	Plays      [][]any `json:"plays"`
	NextCursor *string `json:"next_cursor"`
}

func (a api) collection(w http.ResponseWriter, r *http.Request, query url.Values) {
	selected, err := selectDates(query, false, false, a.now())
	if err != nil || selected == nil {
		invalidQuery(w, "Select a valid start date, end date, and timezone.")
		return
	}
	filter := store.ListenQuery{Bounds: &selected.Bounds}
	if query.Has("cursor") {
		filter.Before, err = decodeCursor(query.Get("cursor"))
		if err != nil {
			invalidQuery(w, err.Error())
			return
		}
	}
	mode := query.Get("mode")
	if mode != "" && mode != "references" {
		invalidQuery(w, "The collection mode is invalid.")
		return
	}
	data, err := a.db.ListCollection(r.Context(), filter, mode == "references")
	if err != nil {
		unavailable(w)
		return
	}
	page := collectionPage{Tracks: data.Tracks, Plays: data.Plays}
	if data.Next != nil {
		page.NextCursor = encodeCursor(data.Next.PlayedAtUnix, data.Next.ID)
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if len(data.Plays) < 100 || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		writeJSON(w, http.StatusOK, page)
		return
	}
	body, err := json.Marshal(page)
	if err != nil {
		unavailable(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	compressed, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	defer compressed.Close()
	_, _ = compressed.Write(body)
}

func acceptsGzip(header string) bool {
	for entry := range strings.SplitSeq(header, ",") {
		coding, parameters, _ := strings.Cut(entry, ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		if parameters == "" {
			return true
		}
		q, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(parameters), "q=")), 64)
		return err == nil && q > 0 && q <= 1
	}
	return false
}
