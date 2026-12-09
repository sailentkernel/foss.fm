package artwork

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const variousArtists = "89ad4ac3-39f7-470e-963a-56509c546377"

type mbArtist struct {
	ID, Name  string
	Aliases   []struct{ Name string }
	Relations []struct {
		Type  string
		Ended bool
		URL   struct{ Resource string }
	}
}

type mbCredit struct {
	Name       string
	JoinPhrase string `json:"joinphrase"`
	Artist     mbArtist
}

type mbGroup struct {
	ID, Title     string
	PrimaryType   string     `json:"primary-type"`
	SecondaryType []string   `json:"secondary-types"`
	Credits       []mbCredit `json:"artist-credit"`
}

type mbRelease struct {
	ID, Title, Status string
	Group             mbGroup    `json:"release-group"`
	Credits           []mbCredit `json:"artist-credit"`
	alternate         []string
}

const musicSearchLimit = 100

type musicSearchResult struct {
	Count    *int
	Releases []mbRelease
}

func (p *Providers) album(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	var failures lookupErrors
	identity := store.ArtworkResult{
		MBID: item.MBID, ReleaseGroupID: item.ReleaseGroupID, ReleaseArtistID: item.ReleaseArtistID,
	}
	if !store.ValidMBID(identity.MBID) {
		identity.MBID = item.ResolvedMBID
	}
	withIdentity := func(image store.ArtworkResult) store.ArtworkResult {
		image.MBID, image.ReleaseGroupID, image.ReleaseArtistID = identity.MBID, identity.ReleaseGroupID, identity.ReleaseArtistID
		return image
	}
	try := func(image store.ArtworkResult, err error) store.ArtworkResult {
		failures.add(err)
		return image
	}

	if identity.MBID != "" {
		if image := try(p.cover(ctx, "release", identity.MBID)); image.Image != nil {
			return withIdentity(image), nil
		}
	} else {
		match, err := p.listenBrainzRelease(ctx, item)
		failures.add(err)
		if match.ID != "" {
			identity.MBID, identity.ReleaseGroupID, identity.ReleaseArtistID = match.ID, match.GroupID, match.ArtistID
			if image := try(p.cover(ctx, "release", match.ID)); image.Image != nil {
				return withIdentity(image), nil
			}
		}
	}

	audioFallback := func() store.ArtworkResult {
		if p.audioDBKey == "" {
			return store.ArtworkResult{}
		}
		album, err := p.findAudioAlbum(ctx, item, identity.ReleaseGroupID)
		failures.add(err)
		if album.ID == "" {
			return store.ArtworkResult{}
		}
		if identity.ReleaseGroupID == "" && store.ValidMBID(album.GroupID) {
			identity.ReleaseGroupID, identity.ReleaseArtistID = album.GroupID, album.ArtistID
		}
		return try(p.audioAlbumImage(ctx, album))
	}
	if image := audioFallback(); image.Image != nil {
		return withIdentity(image), nil
	}
	triedGroup := identity.ReleaseGroupID
	if image := try(p.fanartCover(ctx, identity.ReleaseArtistID, triedGroup)); image.Image != nil {
		return withIdentity(image), nil
	}

	// MusicBrainz supplies verified editions and groups for items the fast
	// paths could not serve. A CAA-only outage needs no release details.
	canUseGroup := p.fanartKey != "" || p.audioDBKey != "" && store.ValidMBID(item.MBID)
	if p.archive.activeWait() != nil && (!canUseGroup || triedGroup != "") {
		return identity, failures.retry()
	}
	var release mbRelease
	if identity.MBID == "" {
		match, err := p.matchRelease(ctx, item)
		failures.add(err)
		if match.ID == "" {
			return identity, failures.retry()
		}
		release, identity.MBID = match, match.ID
		if image := try(p.cover(ctx, "release", match.ID)); image.Image != nil {
			return withIdentity(image), nil
		}
	} else {
		details, err := p.releaseDetails(ctx, identity.MBID)
		failures.add(err)
		release = details
	}
	if ordinaryRelease(release) && store.ValidMBID(release.Group.ID) {
		identity.ReleaseGroupID = release.Group.ID
		identity.ReleaseArtistID = ""
		if len(release.Credits) == 1 {
			identity.ReleaseArtistID = release.Credits[0].Artist.ID
		}
		if release.Group.ID != triedGroup {
			if triedGroup == "" && store.ValidMBID(item.MBID) {
				if image := audioFallback(); image.Image != nil {
					return withIdentity(image), nil
				}
			}
			if image := try(p.fanartCover(ctx, identity.ReleaseArtistID, release.Group.ID)); image.Image != nil {
				return withIdentity(image), nil
			}
		}
		if p.archive.activeWait() == nil {
			group, err := p.releaseGroup(ctx, release.Group.ID)
			failures.add(err)
			if ordinaryGroup(group) && sameName(group.Title, release.Title) && sameCredits(group.Credits, release.Credits) {
				if image := try(p.cover(ctx, "release-group", group.ID)); image.Image != nil {
					return withIdentity(image), nil
				}
			}
		}
	}
	for _, edition := range release.alternate {
		if image := try(p.cover(ctx, "release", edition)); image.Image != nil {
			return withIdentity(image), nil
		}
	}
	return identity, failures.retry()
}

func (p *Providers) releaseDetails(ctx context.Context, id string) (mbRelease, error) {
	if cached, ok := p.releaseMetadata.get(id); ok {
		return cached, nil
	}
	var release mbRelease
	ok, err := p.getJSON(ctx, musicBrainz+"release/"+id, url.Values{
		"fmt": {"json"}, "inc": {"release-groups+artist-credits"},
	}, &release)
	if err != nil {
		return mbRelease{}, err
	}
	if !ok || release.ID != id {
		release = mbRelease{}
	}
	p.releaseMetadata.put(id, release, time.Hour, 2048)
	return release, nil
}

func (p *Providers) releaseGroup(ctx context.Context, id string) (mbGroup, error) {
	if cached, ok := p.groupMetadata.get(id); ok {
		return cached, nil
	}
	var group mbGroup
	ok, err := p.getJSON(ctx, musicBrainz+"release-group/"+id, url.Values{
		"fmt": {"json"}, "inc": {"artist-credits"},
	}, &group)
	if err != nil {
		return mbGroup{}, err
	}
	if !ok || group.ID != id {
		group = mbGroup{}
	}
	p.groupMetadata.put(id, group, time.Hour, 2048)
	return group, nil
}

func (p *Providers) cover(ctx context.Context, kind, id string) (store.ArtworkResult, error) {
	if !store.ValidMBID(id) {
		return store.ArtworkResult{}, nil
	}
	endpoint := coverArt + kind + "/" + id + "/front-"
	if _, miss := p.coverMisses.get(endpoint); miss {
		return store.ArtworkResult{}, nil
	}
	image, mime, err := p.image(ctx, endpoint+"500")
	if errors.Is(err, errThumbnail) || err == nil && len(image) > 0 && mime == "" {
		image, mime, err = p.image(ctx, endpoint+"250")
	}
	if err != nil && !errors.Is(err, errThumbnail) {
		return store.ArtworkResult{}, err
	}
	if mime == "" {
		p.coverMisses.put(endpoint, struct{}{}, time.Hour, 4096)
		return store.ArtworkResult{}, nil
	}
	return store.ArtworkResult{MBID: id, Image: image, MIME: mime, SourceURL: "https://musicbrainz.org/" + kind + "/" + id}, nil
}

func releaseQuery(item store.ArtworkSubject) string {
	if len(item.Credits) == 0 || len(item.Credits) > 4 {
		return ""
	}
	query := []string{"release:" + phrase(item.Name), "status:official"}
	for _, credit := range item.Credits {
		if sameName(credit, "Various Artists") {
			return ""
		}
		name := phrase(credit)
		query = append(query, "(artistname:"+name+" OR creditname:"+name+" OR artist:"+name+")")
	}
	return strings.Join(query, " AND ")
}

func (p *Providers) matchRelease(ctx context.Context, item store.ArtworkSubject) (mbRelease, error) {
	query := releaseQuery(item)
	if query == "" {
		return mbRelease{}, nil
	}
	if verified, ok := p.verifiedAlbums.get(query); ok {
		return verified, nil
	}
	match, cached := p.albums.get(query)
	if !cached {
		var response musicSearchResult
		ok, err := p.getJSON(ctx, musicBrainz+"release", searchQuery(query), &response)
		if err != nil || !ok {
			return mbRelease{}, err
		}
		if response.Count == nil || *response.Count != len(response.Releases) {
			return mbRelease{}, nil
		}
		match = chooseRelease(item, response.Releases)
		p.albums.put(query, match, time.Hour, 2048)
	}
	if match.ID == "" {
		return match, nil
	}
	if !joinedCreditMatches(match.Credits, item.Credits) {
		for _, credit := range item.Credits {
			id, err := p.findArtist(ctx, credit)
			if err != nil || id == "" || !slices.ContainsFunc(match.Credits, func(known mbCredit) bool {
				return known.Artist.ID == id && (sameName(known.Name, credit) || known.Artist.matches(credit))
			}) {
				return mbRelease{}, err
			}
		}
	}
	p.verifiedAlbums.put(query, match, time.Hour, 2048)
	p.releaseMetadata.put(match.ID, match, time.Hour, 2048)
	return match, nil
}

func chooseRelease(item store.ArtworkSubject, releases []mbRelease) mbRelease {
	var match mbRelease
	for _, candidate := range releases {
		if !sameName(candidate.Title, item.Name) || !creditNamesMatch(candidate.Credits, item.Credits) {
			continue
		}
		if !store.ValidMBID(candidate.ID) || !ordinaryRelease(candidate) {
			continue
		}
		if match.ID != "" {
			// Multiple pressings are fine if they refer to the same album
			// and the same credited artists. Different albums are ambiguous.
			if !store.ValidMBID(match.Group.ID) || match.Group.ID != candidate.Group.ID ||
				!sameCredits(match.Credits, candidate.Credits) {
				return mbRelease{}
			}
			if len(match.alternate) < 3 && candidate.ID != match.ID && !slices.Contains(match.alternate, candidate.ID) {
				match.alternate = append(match.alternate, candidate.ID)
			}
			continue
		}
		match = candidate
	}
	return match
}

func searchQuery(query string) url.Values {
	return url.Values{"query": {query}, "fmt": {"json"}, "limit": {strconv.Itoa(musicSearchLimit)}}
}

func phrase(value string) string {
	return "\"" + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + "\""
}

func sameName(first, second string) bool {
	return first != "" && second != "" && store.ArtworkName(first) == store.ArtworkName(second)
}

func ordinaryRelease(release mbRelease) bool {
	return release.Status == "Official" && ordinaryGroup(release.Group) &&
		len(creditIDs(release.Credits)) != 0
}

func ordinaryGroup(group mbGroup) bool {
	return (group.PrimaryType == "Album" || group.PrimaryType == "EP" || group.PrimaryType == "Single") &&
		!slices.Contains(group.SecondaryType, "Compilation")
}

func creditIDs(credits []mbCredit) []string {
	ids := make([]string, 0, len(credits))
	for _, credit := range credits {
		id := credit.Artist.ID
		if !store.ValidMBID(id) || id == variousArtists || slices.Contains(ids, id) {
			return nil
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func sameCredits(first, second []mbCredit) bool {
	firstIDs := creditIDs(first)
	return len(firstIDs) != 0 && slices.Equal(firstIDs, creditIDs(second))
}

// Imports often save a collaboration as a single display credit. Use the
// provider's full join phrases so names containing "&" are never split by guess.
func joinedCreditMatches(credits []mbCredit, names []string) bool {
	if len(names) != 1 || len(credits) < 2 {
		return false
	}
	var joined strings.Builder
	for i, credit := range credits {
		if credit.Name == "" || i < len(credits)-1 && credit.JoinPhrase == "" {
			return false
		}
		joined.WriteString(credit.Name)
		joined.WriteString(credit.JoinPhrase)
	}
	return sameName(joined.String(), names[0])
}

func creditNamesMatch(credits []mbCredit, names []string) bool {
	if joinedCreditMatches(credits, names) {
		return true
	}
	if len(credits) != len(names) {
		return false
	}
	used := make([]bool, len(credits))
	for _, name := range names {
		match := -1
		for i, credit := range credits {
			if !used[i] && (sameName(name, credit.Name) || sameName(name, credit.Artist.Name)) {
				if match != -1 {
					return false
				}
				match = i
			}
		}
		if match == -1 {
			return false
		}
		used[match] = true
	}
	return true
}
