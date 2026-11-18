package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

func (a api) velocity(w http.ResponseWriter, r *http.Request, query url.Values) {
	dates, err := selectDates(query, true, true, a.now())
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	var artists []string
	if query.Has("artists") {
		if json.Unmarshal([]byte(query.Get("artists")), &artists) != nil || artists == nil || len(artists) > 3 {
			invalidQuery(w, "Choose up to three artists.")
			return
		}
		unique := make([]string, 0, len(artists))
		seen := make(map[string]bool, len(artists))
		for _, artist := range artists {
			if !seen[artist] && strings.TrimSpace(artist) != "" {
				unique = append(unique, artist)
				seen[artist] = true
			}
		}
		artists = unique
	}
	result, err := a.db.ReadVelocity(r.Context(), dates.dayBounds(), dates.zone, artists)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
