package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (a api) artistMap(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	limit, err := limitParam(query, 24, 24)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	result, err := a.db.ReadArtistMap(r.Context(), selected.Bounds, limit)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		store.ArtistMap
		Latest *string `json:"latest"`
	}{result, nullableInstant(result.Latest)})
}

func (a api) artistTracks(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	params, err := catalogQuery(query, selected.Bounds)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	artist := query.Get("artist")
	if strings.TrimSpace(artist) == "" || len(artist) > 4096 {
		invalidQuery(w, "Select an artist.")
		return
	}
	result, err := a.db.ReadArtistTracks(r.Context(), params.Bounds, artist, params.Limit, params.Offset)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
