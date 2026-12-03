package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

var connectionSections = []accounts.ProfileSection{accounts.ShareFollowers, accounts.ShareFollowing, accounts.ShareFriends}

func (a api) profileVisibility(w http.ResponseWriter, r *http.Request, _ url.Values) {
	value, err := a.accounts.Store.ProfileVisibility(r.Context(), a.profile.ID)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (a api) saveProfileVisibility(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		Public   *bool                     `json:"public"`
		Sections []accounts.ProfileSection `json:"sections"`
	}
	if !readJSON(w, r, 2048, &input) {
		return
	}
	if input.Public == nil {
		invalidQuery(w, "Choose whether the profile is public.")
		return
	}
	value, err := a.accounts.Store.PutProfileVisibility(r.Context(), a.profile.ID, accounts.ProfileVisibility{
		Public: *input.Public, Sections: input.Sections,
	})
	if errors.Is(err, accounts.ErrInvalid) {
		invalidQuery(w, "Choose which profile sections to share.")
	} else if err != nil {
		unavailable(w)
	} else {
		writeJSON(w, http.StatusOK, value)
	}
}

func profileNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "This profile or section is unavailable.")
}

func profileReadError(w http.ResponseWriter, err error) {
	if errors.Is(err, accounts.ErrProfileUnavailable) {
		profileNotFound(w)
	} else {
		unavailable(w)
	}
}

func profileUsername(w http.ResponseWriter, value string) (string, bool) {
	username := accounts.NormalizeUsername(value)
	if !accounts.ValidProfileUsername(username) {
		invalidQuery(w, "Enter a valid username.")
		return "", false
	}
	return username, true
}

func profileAfter(w http.ResponseWriter, query url.Values) (string, bool) {
	if !query.Has("after") {
		return "", true
	}
	return profileUsername(w, query.Get("after"))
}

type profileRelationship struct {
	Following  bool `json:"following"`
	FollowsYou bool `json:"follows_you"`
}

type publicProfile struct {
	Username      string                    `json:"username"`
	Bio           *string                   `json:"bio,omitempty"`
	AvatarVersion *int64                    `json:"avatar_version,omitempty"`
	Connections   []accounts.ProfileSection `json:"connections"`
	HasListening  bool                      `json:"has_listening,omitempty"`
	Relationship  *profileRelationship      `json:"relationship,omitempty"`
	Overview      *totals                   `json:"overview,omitempty"`
	Artists       *[]rankedArtist           `json:"top_artists,omitempty"`
	Albums        *[]rankedTrack            `json:"top_albums,omitempty"`
	Tracks        *[]rankedTrack            `json:"top_tracks,omitempty"`
	Recent        *[]publicListen           `json:"recent_listens,omitempty"`
	Activity      *[]publicActivityDay      `json:"activity,omitempty"`
}

type publicListen struct {
	Title    string   `json:"title"`
	Artists  []string `json:"artists"`
	PlayedAt string   `json:"played_at"`
}

type publicActivityDay struct {
	Date  string `json:"date"`
	Plays *int64 `json:"plays"`
}

func (a api) viewProfile(w http.ResponseWriter, r *http.Request, query url.Values) {
	username, ok := profileUsername(w, query.Get("username"))
	if !ok {
		return
	}
	view := query.Get("view")
	if view != "" && view != "profile" && view != "listening" {
		invalidQuery(w, "Choose profile or listening.")
		return
	}
	profile, err := a.accounts.Store.SharedProfile(r.Context(), username, a.profile.ID)
	if err != nil {
		profileReadError(w, err)
		return
	}
	shares := profile.Visibility.Shares
	result := publicProfile{Username: profile.Username, Connections: make([]accounts.ProfileSection, 0, len(connectionSections))}
	if shares(accounts.ShareBio) {
		result.Bio = &profile.Bio
	}
	if shares(accounts.ShareAvatar) && profile.HasAvatar {
		result.AvatarVersion = &profile.AvatarVersion
	}
	for _, section := range connectionSections {
		if shares(section) {
			result.Connections = append(result.Connections, section)
		}
	}
	if a.profile.ID != "" && a.profile.ID != profile.ID {
		result.Relationship = &profileRelationship{Following: profile.Following, FollowsYou: profile.FollowsYou}
	}
	result.HasListening = shares(accounts.ShareOverview) || shares(accounts.ShareArtists) || shares(accounts.ShareAlbums) ||
		shares(accounts.ShareTracks) || shares(accounts.ShareRecent) || shares(accounts.ShareActivity)
	if view != "profile" && result.HasListening {
		if err := a.sharedStats(r, profile, &result); err != nil {
			unavailable(w)
			return
		}
		// History is in a separate database. Check visibility again after reading
		// it in case the owner changed their sharing settings in the meantime.
		current, err := a.accounts.Store.SharedProfile(r.Context(), username, a.profile.ID)
		if err != nil {
			profileReadError(w, err)
			return
		}
		if !slices.Equal(profile.Visibility.Sections, current.Visibility.Sections) {
			profileNotFound(w)
			return
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (a api) sharedStats(r *http.Request, profile accounts.SharedProfile, result *publicProfile) error {
	ctx := r.Context()
	v, release, err := a.accounts.Acquire(ctx, profile.ID)
	if err != nil {
		return err
	}
	defer release()
	source, releaseSource := v.Active()
	defer releaseSource()
	shares := profile.Visibility.Shares
	var sections store.SharedSections
	for _, item := range []struct {
		share accounts.ProfileSection
		flag  store.SharedSections
	}{
		{accounts.ShareOverview, store.SharedTotals}, {accounts.ShareArtists, store.SharedArtists},
		{accounts.ShareAlbums, store.SharedAlbums}, {accounts.ShareTracks, store.SharedTracks},
	} {
		if shares(item.share) {
			sections |= item.flag
		}
	}
	if sections != 0 {
		data, err := source.DB.ReadSharedSummary(ctx, sections)
		if err != nil {
			return err
		}
		if sections&store.SharedTotals != 0 {
			summary := wireTotals(data.Totals)
			result.Overview = &summary
		}
		if sections&store.SharedArtists != 0 {
			artists := make([]rankedArtist, 0, len(data.Artists))
			for _, item := range data.Artists {
				artists = append(artists, rankedArtist(item))
			}
			result.Artists = &artists
		}
		if sections&store.SharedAlbums != 0 {
			albums := make([]rankedTrack, 0, len(data.Albums))
			for _, item := range data.Albums {
				albums = append(albums, rankedTrack{Title: item.Title, Artists: item.Artists, Plays: item.Plays})
			}
			result.Albums = &albums
		}
		if sections&store.SharedTracks != 0 {
			tracks := make([]rankedTrack, 0, len(data.Tracks))
			for _, item := range data.Tracks {
				tracks = append(tracks, rankedTrack(item))
			}
			result.Tracks = &tracks
		}
	}
	if shares(accounts.ShareRecent) {
		data, err := source.DB.ListListens(ctx, store.ListenQuery{Limit: 10})
		if err != nil {
			return err
		}
		recent := make([]publicListen, 0, len(data.Items))
		for _, item := range data.Items {
			recent = append(recent, publicListen{
				Title: item.Title, Artists: item.Artists, PlayedAt: time.Unix(item.PlayedAtUnix, 0).UTC().Format(time.RFC3339),
			})
		}
		result.Recent = &recent
	}
	if shares(accounts.ShareActivity) {
		end := calendar.Date(a.now(), time.UTC).AddDate(0, 0, 1)
		selected, err := resolveDates(end.AddDate(0, 0, -30), end, time.UTC)
		if err != nil {
			return err
		}
		data, err := source.DB.ReadActivity(ctx, selected.dayBounds())
		if err != nil {
			return err
		}
		days := make([]publicActivityDay, 0, len(data.Days))
		for _, day := range data.Days {
			days = append(days, publicActivityDay{Date: day.Date, Plays: day.Plays})
		}
		result.Activity = &days
	}
	return nil
}

func (a api) sharedAvatar(w http.ResponseWriter, r *http.Request, query url.Values) {
	username, ok := profileUsername(w, query.Get("username"))
	if !ok {
		return
	}
	if query.Has("version") {
		if _, err := strconv.ParseUint(query.Get("version"), 10, 63); err != nil {
			invalidQuery(w, "Enter a valid profile picture version.")
			return
		}
	}
	data, mime, err := a.accounts.Store.SharedAvatar(r.Context(), username)
	if err != nil {
		profileReadError(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(data)
}

func (a api) profileDirectory(w http.ResponseWriter, r *http.Request, query url.Values) {
	after, ok := profileAfter(w, query)
	if !ok {
		return
	}
	prefix := accounts.NormalizeUsername(query.Get("prefix"))
	if utf8.RuneCountInString(prefix) > 32 {
		invalidQuery(w, "Search for a username of up to 32 characters.")
		return
	}
	page, err := a.accounts.Store.PublicProfiles(r.Context(), prefix, after)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a api) profileConnections(w http.ResponseWriter, r *http.Request, query url.Values) {
	username, ok := profileUsername(w, query.Get("username"))
	if ok {
		a.writeConnections(w, r, query, username, "")
	}
}

func (a api) ownConnections(w http.ResponseWriter, r *http.Request, query url.Values) {
	a.writeConnections(w, r, query, a.profile.Username, a.profile.ID)
}

func (a api) writeConnections(w http.ResponseWriter, r *http.Request, query url.Values, username, ownerID string) {
	after, ok := profileAfter(w, query)
	if !ok {
		return
	}
	kind := accounts.ProfileSection(query.Get("kind"))
	if !slices.Contains(connectionSections, kind) {
		invalidQuery(w, "Choose followers, following, or friends.")
		return
	}
	page, err := a.accounts.Store.ProfileConnections(r.Context(), username, ownerID, kind, after)
	if err != nil {
		profileReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a api) followProfile(w http.ResponseWriter, r *http.Request, _ url.Values) {
	var input struct {
		Username  string `json:"username"`
		Following *bool  `json:"following"`
	}
	if !readJSON(w, r, 2048, &input) {
		return
	}
	username, ok := profileUsername(w, input.Username)
	if !ok {
		return
	}
	if input.Following == nil || username == a.profile.Username {
		invalidQuery(w, "Choose whether to follow another listener.")
		return
	}
	if !a.limit(w, r, accounts.Limit{Key: "follow:" + a.profile.ID, Window: time.Minute, Max: 60}) {
		return
	}
	if err := a.accounts.Store.SetFollowing(r.Context(), a.profile.ID, username, *input.Following); err != nil {
		profileReadError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
