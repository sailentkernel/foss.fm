package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (a api) searchLibrary(w http.ResponseWriter, r *http.Request, query url.Values) {
	kind, sort := query.Get("kind"), query.Get("sort")
	if kind != "artists" && kind != "albums" && kind != "tracks" {
		invalidQuery(w, "Choose an artist, album, or track search.")
		return
	}
	if sort != "" && sort != "plays" && sort != "name" {
		invalidQuery(w, "Sort by plays or name.")
		return
	}
	needle := strings.ToLower(strings.TrimSpace(query.Get("q")))
	if needle == "" || !utf8.ValidString(needle) || utf8.RuneCountInString(needle) > 100 {
		invalidQuery(w, "Enter a search term of 1 to 100 characters.")
		return
	}
	limit, err := limitParam(query, 24, 100)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	var offset int
	if query.Has("offset") {
		raw := query.Get("offset")
		value, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || !decimal.MatchString(raw) || value > 2147483547 {
			invalidQuery(w, "The result offset is invalid.")
			return
		}
		offset = int(value)
	}
	result, err := a.db.SearchLibrary(r.Context(), store.LibraryQuery{Kind: kind, Search: needle, Sort: sort, Offset: offset, Limit: limit})
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
