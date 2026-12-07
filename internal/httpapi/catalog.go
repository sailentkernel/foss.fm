package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func catalogQuery(query url.Values, bounds store.Bounds) (store.CatalogQuery, error) {
	limit, err := limitParam(query, 24, 50)
	if err != nil {
		return store.CatalogQuery{}, err
	}
	result := store.CatalogQuery{Bounds: bounds, Sort: query.Get("sort"), Limit: limit}
	if query.Has("offset") {
		raw := query.Get("offset")
		value, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || !decimal.MatchString(raw) || value > 2147483597 {
			return store.CatalogQuery{}, errors.New("The result offset is invalid.")
		}
		result.Offset = int(value)
	}
	return result, nil
}

func (a api) browseAlbums(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	params, err := catalogQuery(query, selected.Bounds)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	switch params.Sort {
	case "", "plays", "recent", "top", "latest":
	default:
		invalidQuery(w, "Choose an album sort order.")
		return
	}
	data, err := a.db.BrowseAlbums(r.Context(), params)
	if err != nil {
		unavailable(w)
		return
	}
	items := make([]profileAlbum, 0, len(data.Items))
	for _, album := range data.Items {
		items = append(items, wireAlbumSummary(album))
	}
	writeJSON(w, http.StatusOK, struct {
		Items      []profileAlbum `json:"items"`
		NextOffset *int           `json:"next_offset"`
		Revision   int64          `json:"data_revision"`
	}{items, data.NextOffset, data.Revision})
}

type catalogArtist struct {
	Name      string        `json:"name"`
	Plays     int64         `json:"plays"`
	Tracks    int64         `json:"tracks"`
	Seconds   int64         `json:"seconds"`
	Known     int64         `json:"known"`
	Estimated int64         `json:"estimated"`
	Recent    string        `json:"recent"`
	Cover     *profileAlbum `json:"cover,omitempty"`
}

func (a api) browseArtists(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	params, err := catalogQuery(query, selected.Bounds)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	switch params.Sort {
	case "", "plays", "seconds", "recent":
	default:
		invalidQuery(w, "Choose an artist sort order.")
		return
	}
	for name, target := range map[string]*bool{"covers": &params.Covers, "positive_only": &params.PositiveOnly} {
		if query.Has(name) {
			flag := query.Get(name)
			if flag != "true" && flag != "false" {
				invalidQuery(w, "Choose true or false for "+name+".")
				return
			}
			*target = flag == "true"
		}
	}
	data, err := a.db.BrowseArtists(r.Context(), params)
	if err != nil {
		unavailable(w)
		return
	}
	items := make([]catalogArtist, 0, len(data.Items))
	for _, item := range data.Items {
		var album *profileAlbum
		if item.Cover != nil {
			value := wireAlbumSummary(*item.Cover)
			album = &value
		}
		items = append(items, catalogArtist{item.Name, item.Plays, item.Tracks, item.Seconds,
			item.Known, item.Estimated, instant(item.Recent), album})
	}
	writeJSON(w, http.StatusOK, struct {
		Items      []catalogArtist `json:"items"`
		NextOffset *int            `json:"next_offset"`
		Count      int64           `json:"count"`
		TotalCount int64           `json:"total_count"`
		Total      int64           `json:"total"`
		Revision   int64           `json:"data_revision"`
	}{items, data.NextOffset, data.Count, data.TotalCount, data.Total, data.Revision})
}

func wireAlbumSummary(album store.AlbumSummary) profileAlbum {
	return profileAlbum{rankedAlbum{album.ListenID, album.Title, album.Artists, album.ReleaseMBID, album.Plays}, album.Key}
}
