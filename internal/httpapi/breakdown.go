package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func excludedArtists(query url.Values) ([]string, error) {
	if !query.Has("exclude") {
		return nil, nil
	}
	var excluded []string
	if json.Unmarshal([]byte(query.Get("exclude")), &excluded) != nil || excluded == nil || len(excluded) > 4 {
		return nil, errors.New("Choose up to four artist names to exclude.")
	}
	return excluded, nil
}

func (a api) breakdown(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	excluded, err := excludedArtists(query)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	var day *store.DayBounds
	switch query.Get("mode") {
	case "day":
		if selected.days() != 1 || len(excluded) != 0 {
			invalidQuery(w, "Choose one day for the daily breakdown.")
			return
		}
		bounds := selected.dayBounds()
		day = &bounds[0]
	case "":
		if selected.days() > 31 {
			invalidQuery(w, "Choose up to 31 dates for the listening breakdown.")
			return
		}
	default:
		invalidQuery(w, "The breakdown mode is invalid.")
		return
	}
	result, err := a.db.ReadBreakdown(r.Context(), selected.Bounds, day, excluded)
	if err != nil {
		unavailable(w)
		return
	}
	response := struct {
		store.Breakdown
		Album  *profileAlbum `json:"album,omitempty"`
		Recent []listen      `json:"recent,omitempty"`
	}{Breakdown: result}
	if result.Album != nil {
		album := wireAlbumSummary(*result.Album)
		response.Album = &album
	}
	for _, row := range result.Recent {
		response.Recent = append(response.Recent, wireListen(row))
	}
	writeJSON(w, http.StatusOK, response)
}
