package httpapi

import (
	"net/http"
	"net/url"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type totals struct {
	Plays                      int64 `json:"plays"`
	UniqueTracks               int64 `json:"unique_tracks"`
	UniqueArtists              int64 `json:"unique_artists"`
	KnownDurationSeconds       int64 `json:"known_duration_seconds"`
	PlaysWithDuration          int64 `json:"plays_with_duration"`
	PlaysWithoutDuration       int64 `json:"plays_without_duration"`
	EstimatedDurationSeconds   int64 `json:"estimated_duration_seconds"`
	PlaysWithEstimatedDuration int64 `json:"plays_with_estimated_duration"`
}

func wireTotals(value store.Totals) totals {
	return totals{
		Plays: value.Plays, UniqueTracks: value.UniqueTracks, UniqueArtists: value.UniqueArtists,
		KnownDurationSeconds: value.KnownDurationSeconds, PlaysWithDuration: value.PlaysWithDuration,
		PlaysWithoutDuration: value.PlaysWithoutDuration, EstimatedDurationSeconds: value.EstimatedDurationSeconds,
		PlaysWithEstimatedDuration: value.PlaysWithEstimatedDuration,
	}
}

type statsRange struct {
	Range    dateRange `json:"range"`
	Coverage coverage  `json:"coverage"`
}

type overview struct {
	statsRange
	Totals totals `json:"totals"`
}

func statsRoute(limitSpan bool, handler func(api, http.ResponseWriter, *http.Request, url.Values, selection)) func(api, http.ResponseWriter, *http.Request, url.Values) {
	return func(a api, w http.ResponseWriter, r *http.Request, query url.Values) {
		selected, err := selectDates(query, true, limitSpan, a.now())
		if err != nil {
			invalidQuery(w, err.Error())
			return
		}
		handler(a, w, r, query, *selected)
	}
}

func (a api) overview(w http.ResponseWriter, r *http.Request, _ url.Values, selected selection) {
	data, err := a.db.ReadOverview(r.Context(), selected.Bounds)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, overview{
		statsRange: statsRange{selected.wire(), wireCoverage(data.Coverage)}, Totals: wireTotals(data.Totals),
	})
}

type rankedArtist struct {
	Artist string `json:"artist"`
	Plays  int64  `json:"plays"`
}

type rankedTrack struct {
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Plays   int64    `json:"plays"`
}

type rankings struct {
	statsRange
	Artists []rankedArtist `json:"artists"`
	Tracks  []rankedTrack  `json:"tracks"`
	Albums  []rankedAlbum  `json:"albums"`
}

type rankedAlbum struct {
	ListenID    string   `json:"listen_id"`
	Title       string   `json:"title"`
	Artists     []string `json:"artists"`
	ReleaseMBID string   `json:"release_mbid,omitempty"`
	Plays       int64    `json:"plays"`
}

func (a api) rankings(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	limit, err := limitParam(query, 10, 50)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	data, err := a.db.ReadRankings(r.Context(), selected.Bounds, limit)
	if err != nil {
		unavailable(w)
		return
	}
	result := rankings{
		statsRange: statsRange{selected.wire(), wireCoverage(data.Coverage)},
		Artists:    make([]rankedArtist, 0, len(data.Artists)), Tracks: make([]rankedTrack, 0, len(data.Tracks)),
		Albums: make([]rankedAlbum, 0, len(data.Albums)),
	}
	for _, artist := range data.Artists {
		result.Artists = append(result.Artists, rankedArtist(artist))
	}
	for _, track := range data.Tracks {
		result.Tracks = append(result.Tracks, rankedTrack(track))
	}
	for _, album := range data.Albums {
		result.Albums = append(result.Albums, rankedAlbum(album))
	}
	writeJSON(w, http.StatusOK, result)
}

type activityDay struct {
	Date       string        `json:"date"`
	Plays      *int64        `json:"plays"`
	ScanStatus string        `json:"scan_status"`
	Album      *profileAlbum `json:"album,omitempty"`
	Artists    []string      `json:"artists,omitempty"`
	Segments   []int64       `json:"segments,omitempty"`
}

type activity struct {
	statsRange
	Days []activityDay `json:"days"`
}

func (a api) activity(w http.ResponseWriter, r *http.Request, query url.Values, selected selection) {
	var details []string
	switch detail := query.Get("detail"); detail {
	case "":
	case "album", "artists":
		details = append(details, detail)
	default:
		invalidQuery(w, "Choose album or artists for daily details.")
		return
	}
	data, err := a.db.ReadActivity(r.Context(), selected.dayBounds(), details...)
	if err != nil {
		unavailable(w)
		return
	}
	result := activity{
		statsRange: statsRange{selected.wire(), wireCoverage(data.Coverage)},
		Days:       make([]activityDay, 0, len(data.Days)),
	}
	for _, day := range data.Days {
		item := activityDay{Date: day.Date, Plays: day.Plays, ScanStatus: day.ScanStatus, Artists: day.Artists, Segments: day.Segments}
		if day.Album != nil {
			album := wireAlbumSummary(*day.Album)
			item.Album = &album
		}
		result.Days = append(result.Days, item)
	}
	writeJSON(w, http.StatusOK, result)
}

type period struct {
	Range  dateRange `json:"range"`
	Totals totals    `json:"totals"`
}

type comparison struct {
	Current      period   `json:"current"`
	Previous     period   `json:"previous"`
	Coverage     coverage `json:"coverage"`
	PlayDelta    *int64   `json:"play_delta"`
	PlayDeltaPct *float64 `json:"play_delta_pct"`
}

func (a api) comparison(w http.ResponseWriter, r *http.Request, _ url.Values, selected selection) {
	previous, err := resolveDates(selected.start.AddDate(0, 0, -selected.days()), selected.start, selected.zone)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	data, err := a.db.ReadComparison(r.Context(), selected.Bounds, previous.Bounds)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, comparison{
		Current: period{selected.wire(), wireTotals(data.Current)}, Previous: period{previous.wire(), wireTotals(data.Previous)},
		Coverage: wireCoverage(data.Coverage), PlayDelta: data.Delta, PlayDeltaPct: data.DeltaPct,
	})
}
