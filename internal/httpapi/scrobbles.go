package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

var (
	viewerID   = regexp.MustCompile(`^[a-f0-9]{64}\.[1-9][0-9]*$`)
	cursorText = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
	decimal    = regexp.MustCompile(`^[0-9]+$`)
)

type listen struct {
	ID                 string   `json:"id"`
	PlayedAt           string   `json:"played_at"`
	Title              string   `json:"title"`
	Artists            []string `json:"artists"`
	Album              *string  `json:"album"`
	AlbumArtists       []string `json:"album_artists,omitempty"`
	ReleaseMBID        string   `json:"release_mbid,omitempty"`
	DurationSeconds    *int64   `json:"duration_seconds"`
	TrackLengthSeconds *int64   `json:"track_length_seconds,omitempty"`
}

type listenPage struct {
	Items      []listen `json:"items"`
	NextCursor *string  `json:"next_cursor"`
	Coverage   coverage `json:"coverage"`
}

func (a api) recent(w http.ResponseWriter, r *http.Request, query url.Values) {
	params, err := listenParams(query)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	page, err := a.readListens(r, params)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func listenParams(query url.Values) (store.ListenQuery, error) {
	limit, err := limitParam(query, 25, 100)
	if err != nil {
		return store.ListenQuery{}, err
	}
	result := store.ListenQuery{Limit: limit}
	if query.Has("cursor") {
		result.Before, err = decodeCursor(query.Get("cursor"))
	}
	return result, err
}

func limitParam(query url.Values, fallback, max int) (int, error) {
	if !query.Has("limit") {
		return fallback, nil
	}
	value := query.Get("limit")
	limit, err := strconv.Atoi(value)
	if err != nil || !decimal.MatchString(value) || limit < 1 || limit > max {
		return 0, fmt.Errorf("limit must be a whole number from 1 to %d.", max)
	}
	return limit, nil
}

func decodeCursor(value string) (*store.Position, error) {
	invalid := errors.New("The cursor is invalid.")
	if !cursorText.MatchString(value) {
		return nil, invalid
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return nil, invalid
	}
	var parts []json.RawMessage
	var position store.Position
	var epoch *int64
	if json.Unmarshal(decoded, &parts) != nil || len(parts) != 2 ||
		json.Unmarshal(parts[0], &epoch) != nil || epoch == nil ||
		!calendar.ValidUnix(*epoch) ||
		json.Unmarshal(parts[1], &position.ID) != nil || !viewerID.MatchString(position.ID) {
		return nil, invalid
	}
	position.PlayedAtUnix = *epoch
	return &position, nil
}

func (a api) readListens(r *http.Request, query store.ListenQuery) (listenPage, error) {
	page, err := a.db.ListListens(r.Context(), query)
	if err != nil {
		return listenPage{}, err
	}
	result := listenPage{Items: make([]listen, 0, len(page.Items)), Coverage: wireCoverage(page.Coverage)}
	for _, item := range page.Items {
		result.Items = append(result.Items, wireListen(item))
	}
	if page.HasMore {
		result.NextCursor = encodeCursor(page.Items[len(page.Items)-1].PlayedAtUnix, page.Items[len(page.Items)-1].ID)
	}
	return result, nil
}

func wireListen(item store.Listen) listen {
	return listen{
		ID: item.ID, PlayedAt: instant(item.PlayedAtUnix), Title: item.Title,
		Artists: item.Artists, Album: item.Album, DurationSeconds: item.DurationSeconds,
		AlbumArtists: item.AlbumArtists, ReleaseMBID: item.ReleaseMBID, TrackLengthSeconds: item.TrackLengthSeconds,
	}
}

func encodeCursor(epoch int64, id string) *string {
	body, _ := json.Marshal([]any{epoch, id})
	encoded := base64.RawURLEncoding.EncodeToString(body)
	return &encoded
}

type historyPage struct {
	listenPage
	Range *dateRange `json:"range"`
}

func (a api) history(w http.ResponseWriter, r *http.Request, query url.Values) {
	params, err := listenParams(query)
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	selected, err := applyHistoryFilters(&params, query, a.now())
	if err != nil {
		invalidQuery(w, err.Error())
		return
	}
	var applied *dateRange
	if selected != nil {
		wire := selected.wire()
		applied = &wire
	}
	page, err := a.readListens(r, params)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, historyPage{listenPage: page, Range: applied})
}

func applyHistoryFilters(params *store.ListenQuery, query url.Values, now time.Time) (*selection, error) {
	selected, err := selectDates(query, false, false, now)
	if err != nil {
		return nil, err
	}
	if selected != nil {
		params.Bounds = &selected.Bounds
	}
	text := query.Get("q")
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 100 {
		return nil, errors.New("q must contain at most 100 Unicode characters.")
	}
	params.Search = strings.ToLower(strings.TrimSpace(text))
	params.ExcludedArtists, err = excludedArtists(query)
	if err != nil {
		return nil, err
	}
	return selected, listenScope(params, query)
}

func listenScope(params *store.ListenQuery, query url.Values) error {
	params.Artist = query.Get("artist")
	if query.Has("track") {
		title, artists, ok := readIdentity(query.Get("track"), false)
		if !ok {
			return errors.New("The track identity is invalid.")
		}
		params.Track = &store.TrackIdentity{Title: title, Artists: artists}
	}
	if query.Has("album") {
		title, artists, ok := readIdentity(query.Get("album"), true)
		if !ok {
			return errors.New("The album identity is invalid.")
		}
		params.Album = &store.AlbumIdentity{Title: title, Artists: artists}
		if artists == nil {
			params.Album.ReleaseMBID = title
		}
	}
	return nil
}

func readIdentity(value string, allowRelease bool) (string, []string, bool) {
	var parts []json.RawMessage
	var title string
	var artists []string
	if json.Unmarshal([]byte(value), &parts) != nil || len(parts) < 1 || len(parts) > 2 ||
		json.Unmarshal(parts[0], &title) != nil || title == "" {
		return "", nil, false
	}
	if len(parts) == 1 {
		return title, nil, allowRelease
	}
	if json.Unmarshal(parts[1], &artists) != nil || len(artists) == 0 {
		return "", nil, false
	}
	return title, artists, true
}
