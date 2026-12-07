package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (a api) artistGenres(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		Artist   string `json:"artist"`
		SourceID string `json:"source_id"`
	}
	if !readJSON(w, r, 4096, &input) {
		return
	}
	if a.source == nil || a.source.ID != input.SourceID {
		writeError(w, http.StatusConflict, "source_changed", "Reload foss.fm to look up genres for this source.")
		return
	}
	if strings.TrimSpace(input.Artist) == "" || len(input.Artist) > 1000 {
		invalidQuery(w, "Choose an artist from your listening history.")
		return
	}
	if !a.limit(w, r, accounts.Limit{Key: "genres:" + a.profile.ID, Window: time.Minute, Max: 30}) {
		return
	}
	page, err := a.source.DB.ListListens(r.Context(), store.ListenQuery{Artist: input.Artist, Limit: 1})
	if err != nil {
		unavailable(w)
		return
	}
	if len(page.Items) == 0 {
		writeError(w, http.StatusNotFound, "not_found", "That artist is not in your imported listening history.")
		return
	}
	if !trySlot(w, a.protection.genreLookups) {
		return
	}
	defer func() { <-a.protection.genreLookups }()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	genres, err := a.accounts.ArtistGenres(ctx, input.Artist)
	if err != nil {
		writeError(w, http.StatusBadGateway, "genre_lookup_unavailable", "MusicBrainz is temporarily unavailable. Try again shortly.")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Genres []string `json:"genres"`
	}{genres})
}
