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

func (p *Providers) album(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	var release mbRelease
	if store.ValidMBID(item.MBID) {
		release.ID = item.MBID
	} else {
		var err error
		release, err = p.matchRelease(ctx, item)
		if err != nil || release.ID == "" {
			return store.ArtworkResult{}, err
		}
	}
	result, err := p.cover(ctx, "release", release.ID)
	if err != nil {
		// The match is already verified. Keep its ID for the next cover attempt.
		result.MBID = release.ID
		return result, err
	}
	if result.Image != nil {
		return result, err
	}
	if release.Group.ID == "" {
		ok, err := p.getJSON(ctx, musicBrainz+"release/"+release.ID, url.Values{
			"fmt": {"json"}, "inc": {"release-groups+artist-credits"},
		}, &release)
		if err != nil || !ok || release.ID != item.MBID {
			return store.ArtworkResult{}, err
		}
	}
	if store.ValidMBID(release.Group.ID) && ordinaryRelease(release) {
		var group mbGroup
		ok, err := p.getJSON(ctx, musicBrainz+"release-group/"+release.Group.ID, url.Values{
			"fmt": {"json"}, "inc": {"artist-credits"},
		}, &group)
		if err != nil {
			return store.ArtworkResult{}, err
		}
		if ok && group.ID == release.Group.ID && ordinaryGroup(group) &&
			sameName(group.Title, release.Title) && sameCredits(group.Credits, release.Credits) {
			result, err = p.cover(ctx, "release-group", group.ID)
			if err != nil || result.Image != nil {
				return result, err
			}
		}
	}
	for _, edition := range release.alternate {
		result, err = p.cover(ctx, "release", edition)
		if err != nil || result.Image != nil {
			return result, err
		}
	}
	return store.ArtworkResult{}, nil
}

func (p *Providers) cover(ctx context.Context, kind, id string) (store.ArtworkResult, error) {
	endpoint := coverArt + kind + "/" + id + "/front-"
	image, mime, err := p.image(ctx, endpoint+"500")
	if errors.Is(err, errThumbnail) || err == nil && len(image) > 0 && mime == "" {
		image, mime, err = p.image(ctx, endpoint+"250")
	}
	if err != nil || mime == "" {
		return store.ArtworkResult{}, err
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
	if match.ID == "" || joinedCreditMatches(match.Credits, item.Credits) {
		if match.ID != "" {
			p.verifiedAlbums.put(query, match, time.Hour, 2048)
		}
		return match, nil
	}
	for _, credit := range item.Credits {
		id, err := p.findArtist(ctx, credit)
		if err != nil || id == "" || !slices.ContainsFunc(match.Credits, func(known mbCredit) bool {
			return known.Artist.ID == id && (sameName(known.Name, credit) || known.Artist.matches(credit))
		}) {
			return mbRelease{}, err
		}
	}
	p.verifiedAlbums.put(query, match, time.Hour, 2048)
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
