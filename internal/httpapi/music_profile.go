package httpapi

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type profileAlbum struct {
	rankedAlbum
	Key string `json:"key"`
}

type profileTrack struct {
	Row   listen `json:"row"`
	Plays int64  `json:"plays"`
}

type musicProfile struct {
	FirstPlayed *string        `json:"first_played"`
	Plays       int64          `json:"plays"`
	Seconds     int64          `json:"seconds"`
	Known       int64          `json:"known"`
	Estimated   int64          `json:"estimated"`
	AlbumCount  int64          `json:"album_count"`
	Albums      []profileAlbum `json:"albums"`
	Tracks      []profileTrack `json:"tracks"`
	Recent      []listen       `json:"recent"`
	Latest      *listen        `json:"latest"`
}

func (a api) musicProfile(w http.ResponseWriter, r *http.Request, query url.Values) {
	var filter store.ListenQuery
	if err := listenScope(&filter, query); err != nil {
		invalidQuery(w, err.Error())
		return
	}
	if filter.Artist == "" && filter.Album == nil && filter.Track == nil {
		invalidQuery(w, "Select an artist, album, or track.")
		return
	}
	selected, err := selectDates(query, false, false, a.now())
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	if selected != nil {
		filter.Bounds = &selected.Bounds
	}
	var offset int
	if query.Has("album_offset") {
		raw := query.Get("album_offset")
		value, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || !decimal.MatchString(raw) {
			invalidQuery(w, "The album offset is invalid.")
			return
		}
		offset = int(value)
	}
	data, err := a.db.ReadMusicProfile(r.Context(), filter, 24, offset)
	if err != nil {
		unavailable(w)
		return
	}
	result := musicProfile{Plays: data.Plays, Seconds: data.Seconds, Known: data.Known, Estimated: data.Estimated,
		AlbumCount: data.AlbumCount, Albums: make([]profileAlbum, 0, len(data.Albums)),
		Tracks: make([]profileTrack, 0, len(data.Tracks)), Recent: make([]listen, 0, len(data.Recent))}
	if data.FirstPlayed != nil {
		value := instant(*data.FirstPlayed)
		result.FirstPlayed = &value
	}
	if data.Latest != nil {
		value := wireListen(*data.Latest)
		result.Latest = &value
	}
	for _, album := range data.Albums {
		result.Albums = append(result.Albums, wireAlbumSummary(album))
	}
	for _, track := range data.Tracks {
		result.Tracks = append(result.Tracks, profileTrack{wireListen(track.Listen), track.Plays})
	}
	for _, item := range data.Recent {
		result.Recent = append(result.Recent, wireListen(item))
	}
	writeJSON(w, http.StatusOK, result)
}
