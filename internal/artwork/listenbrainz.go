package artwork

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type listenRelease struct {
	ID, GroupID, ArtistID string
}

func (p *Providers) listenBrainzRelease(ctx context.Context, item store.ArtworkSubject) (listenRelease, error) {
	if p.listenBrainzToken == "" || len(item.Credits) != 1 || item.TrackTitle == "" ||
		item.TrackArtist == "" || sameName(item.TrackArtist, "Various Artists") || sameName(item.Credits[0], "Various Artists") ||
		utf8.RuneCountInString(item.TrackTitle+item.TrackArtist+item.Name) > 250 {
		return listenRelease{}, nil
	}
	key := strings.Join([]string{item.TrackArtist, item.TrackTitle, item.Name}, "\x00")
	if match, cached := p.listenReleases.get(key); cached {
		return match, nil
	}
	var response struct {
		ID        string   `json:"release_mbid"`
		Title     string   `json:"release_name"`
		Track     string   `json:"recording_name"`
		Artist    string   `json:"artist_credit_name"`
		ArtistIDs []string `json:"artist_mbids"`
		Metadata  struct {
			Release struct {
				ID      string `json:"mbid"`
				Title   string `json:"name"`
				Artist  string `json:"album_artist_name"`
				GroupID string `json:"release_group_mbid"`
			}
		}
	}
	_, err := p.getJSON(ctx, listenBrainzAPI, url.Values{
		"artist_name": {item.TrackArtist}, "recording_name": {item.TrackTitle}, "release_name": {item.Name},
		"metadata": {"true"}, "inc": {"release"},
	}, &response)
	if err != nil {
		return listenRelease{}, err
	}
	var match listenRelease
	// ListenBrainz may return a recording from a different release, including a
	// compilation. The appended release metadata can also refer to another
	// pressing of the recording, so require that it describes the mapped ID.
	release := response.Metadata.Release
	if store.ValidMBID(response.ID) && strings.EqualFold(release.ID, response.ID) &&
		sameName(response.Title, item.Name) && sameName(release.Title, item.Name) &&
		sameName(response.Track, item.TrackTitle) && sameName(response.Artist, item.TrackArtist) &&
		sameName(release.Artist, item.Credits[0]) && len(response.ArtistIDs) == 1 &&
		store.ValidMBID(response.ArtistIDs[0]) && response.ArtistIDs[0] != variousArtists {
		match.ID = strings.ToLower(response.ID)
		if sameName(item.TrackArtist, item.Credits[0]) {
			match.ArtistID = strings.ToLower(response.ArtistIDs[0])
		}
		if store.ValidMBID(release.GroupID) {
			match.GroupID = strings.ToLower(release.GroupID)
		}
	}
	p.listenReleases.put(key, match, time.Hour, 2048)
	return match, nil
}
