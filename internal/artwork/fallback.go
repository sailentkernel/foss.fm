package artwork

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const audioDBAPI = "https://www.theaudiodb.com/api/v1/json/"
const fanartAPI = "https://webservice.fanart.tv/v3.2/music/"

var audioDBID = regexp.MustCompile(`^[0-9]+$`)

type audioArtist struct {
	ID      string `json:"idArtist"`
	Name    string `json:"strArtist"`
	MBID    string `json:"strMusicBrainzID"`
	Thumb   string `json:"strArtistThumb"`
	License string `json:"strCreativeCommons"`
}

type audioAlbum struct {
	ID       string `json:"idAlbum"`
	Title    string `json:"strAlbum"`
	Artist   string `json:"strArtist"`
	ArtistID string `json:"strMusicBrainzArtistID"`
	GroupID  string `json:"strMusicBrainzID"`
	Thumb    string `json:"strAlbumThumb"`
}

type fanartCover struct {
	URL, Copyright string
}

type fanartCatalog struct {
	ArtistID string `json:"mbid_id"`
	Albums   []struct {
		GroupID string        `json:"release_group_id"`
		Covers  []fanartCover `json:"albumcover"`
	}
}

func audioDBHost(host string) bool {
	return host == "www.theaudiodb.com" || host == "theaudiodb.com" || host == "r2.theaudiodb.com"
}

func (p *Providers) audioEndpoint(path string) string {
	return audioDBAPI + url.PathEscape(p.audioDBKey) + "/" + path
}

func (p *Providers) findAudioArtist(ctx context.Context, item store.ArtworkSubject) (audioArtist, error) {
	key := store.ArtworkName(item.Name) + "/" + item.MBID
	if artist, exists := p.audioArtists.get(key); exists {
		return artist, nil
	}
	endpoint, query := "search.php", url.Values{"s": {item.Name}}
	verifiedID := item.MBID
	if !store.ValidMBID(verifiedID) {
		verifiedID, _ = p.artists.get(store.ArtworkName(item.Name))
	}
	if store.ValidMBID(verifiedID) {
		endpoint, query = "artist-mb.php", url.Values{"i": {verifiedID}}
	}
	var response struct{ Artists []audioArtist }
	ok, err := p.getJSON(ctx, p.audioEndpoint(endpoint), query, &response)
	if !ok || err != nil {
		return audioArtist{}, err
	}
	var match audioArtist
	for _, artist := range response.Artists {
		if (verifiedID == "" && sameName(artist.Name, item.Name)) ||
			(verifiedID != "" && strings.EqualFold(verifiedID, artist.MBID)) {
			if match.ID != "" && match.ID != artist.ID {
				match = audioArtist{}
				break
			}
			if audioDBID.MatchString(artist.ID) {
				match = artist
			}
		}
	}
	p.audioArtists.put(key, match, time.Hour, 2048)
	return match, nil
}

// Cache the entire response for an artist. Free API responses can be partial,
// so album names absent from the artist search still get an exact search.
func (p *Providers) audioAlbumSearch(ctx context.Context, artist, title string) ([]audioAlbum, error) {
	key := store.ArtworkName(artist) + "\x00" + store.ArtworkName(title)
	if albums, exists := p.audioAlbums.get(key); exists {
		return albums, nil
	}
	query := url.Values{"s": {artist}}
	if title != "" {
		query.Set("a", title)
	}
	var response struct{ Album []audioAlbum }
	ok, err := p.getJSON(ctx, p.audioEndpoint("searchalbum.php"), query, &response)
	if !ok || err != nil {
		return nil, err
	}
	p.audioAlbums.put(key, response.Album, time.Hour, 1024)
	return response.Album, nil
}

func (p *Providers) findAudioAlbum(ctx context.Context, item store.ArtworkSubject) (audioAlbum, error) {
	if len(item.Credits) != 1 || store.ValidMBID(item.MBID) {
		return audioAlbum{}, nil
	}
	artist := item.Credits[0]
	verifiedID, _ := p.artists.get(store.ArtworkName(artist))
	matches := func(album audioAlbum) bool {
		return sameName(album.Artist, artist) && sameName(album.Title, item.Name) &&
			(verifiedID == "" || strings.EqualFold(verifiedID, album.ArtistID))
	}
	catalog, err := p.audioAlbumSearch(ctx, artist, "")
	if err != nil {
		return audioAlbum{}, err
	}
	// Prefer a targeted response for albums missing from the artist's catalog.
	if !slices.ContainsFunc(catalog, matches) {
		catalog, err = p.audioAlbumSearch(ctx, artist, item.Name)
		if err != nil {
			return audioAlbum{}, err
		}
	}
	var match audioAlbum
	for _, album := range catalog {
		if matches(album) && audioDBID.MatchString(album.ID) {
			if match.ID != "" && match.ID != album.ID {
				return audioAlbum{}, nil
			}
			match = album
		}
	}
	return match, nil
}

func (p *Providers) verifiedFanartIDs(job store.ArtworkJob) (artist, group string) {
	release, ok := p.verifiedAlbums.get(releaseQuery(job.ArtworkSubject))
	if !ok || len(release.Credits) != 1 ||
		(store.ValidMBID(job.MBID) && job.MBID != release.ID && !slices.Contains(release.alternate, job.MBID)) {
		return "", ""
	}
	return release.Credits[0].Artist.ID, release.Group.ID
}

func (p *Providers) fanartCover(ctx context.Context, artist, group string) (store.ArtworkResult, error) {
	if p.fanartKey == "" || !store.ValidMBID(artist) || !store.ValidMBID(group) {
		return store.ArtworkResult{}, nil
	}
	catalog, exists := p.fanartAlbums.get(artist)
	if !exists {
		ok, err := p.getJSON(ctx, fanartAPI+artist, nil, &catalog)
		if err != nil {
			return store.ArtworkResult{}, err
		}
		if ok && !strings.EqualFold(catalog.ArtistID, artist) {
			return store.ArtworkResult{}, nil
		}
		p.fanartAlbums.put(artist, catalog, time.Hour, 256)
	}
	for _, album := range catalog.Albums {
		if !strings.EqualFold(album.GroupID, group) {
			continue
		}
		for _, cover := range album.Covers {
			src := httpsURL(cover.URL, "assets.fanart.tv")
			if _, ok := strings.CutPrefix(src, "https://assets.fanart.tv/fanart/music/"); !ok {
				continue
			}
			preview := strings.Replace(src, "/fanart/music/", "/bigpreview/music/", 1)
			return p.backupImage(ctx, preview, "https://fanart.tv/", cover.Copyright, "")
		}
	}
	return store.ArtworkResult{}, nil
}

func (p *Providers) backupImage(ctx context.Context, src, source, credit, license string) (store.ArtworkResult, error) {
	if src == "" {
		return store.ArtworkResult{}, nil
	}
	data, mime, err := p.image(ctx, src)
	if err != nil || mime == "" {
		return store.ArtworkResult{}, err
	}
	link, _ := commonsLicense(license)
	if link == "" {
		license = ""
	}
	credit = creditText(credit)
	if len(credit) > 1000 {
		credit = ""
	}
	return store.ArtworkResult{Image: data, MIME: mime, SourceURL: source, Credit: credit, License: license, LicenseURL: link}, nil
}

func audioThumb(raw string) string {
	link, err := url.Parse(raw)
	if err != nil || link.Scheme != "https" || link.User != nil || !audioDBHost(link.Host) ||
		!strings.HasPrefix(link.Path, "/images/media/") {
		return ""
	}
	return link.String()
}

func (p *Providers) backupArtwork(ctx context.Context, job store.ArtworkJob) (store.ArtworkResult, error) {
	if wait := p.music.activeWait(); wait == nil || wait.quickRetry {
		return store.ArtworkResult{}, nil
	}
	var audioErr error
	artistID, groupID := p.verifiedFanartIDs(job)
	if p.audioDBKey != "" && p.audioDB.activeWait() == nil {
		if job.Kind == "artist" {
			artist, err := p.findAudioArtist(ctx, job.ArtworkSubject)
			if err != nil || artist.ID == "" {
				return store.ArtworkResult{}, err
			}
			return p.backupImage(ctx, audioThumb(artist.Thumb), "https://www.theaudiodb.com/artist/"+artist.ID, "", artist.License)
		}
		album, err := p.findAudioAlbum(ctx, job.ArtworkSubject)
		audioErr = err
		if album.ID != "" {
			if artistID == "" && groupID == "" {
				artistID, groupID = album.ArtistID, album.GroupID
			}
			image, err := p.backupImage(ctx, audioThumb(album.Thumb), "https://www.theaudiodb.com/album/"+album.ID, "", "")
			if image.Image != nil {
				return image, nil
			}
			audioErr = err
		}
	}
	if wait := p.music.activeWait(); job.Kind == "album" && wait != nil && !wait.quickRetry && p.fanart.activeWait() == nil {
		image, err := p.fanartCover(ctx, artistID, groupID)
		if image.Image != nil || err != nil {
			return image, err
		}
	}
	return store.ArtworkResult{}, audioErr
}
