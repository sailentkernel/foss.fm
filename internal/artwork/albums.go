package artwork

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const variousArtists = "89ad4ac3-39f7-470e-963a-56509c546377"

type mbArtist struct {
	ID, Name  string
	Relations []struct {
		Type string
		URL  struct{ Resource string }
	}
}

type mbCredit struct {
	Name   string
	Artist mbArtist
}

type mbGroup struct {
	ID, Title     string
	PrimaryType   string     `json:"primary-type"`
	SecondaryType []string   `json:"secondary-types"`
	Credits       []mbCredit `json:"artist-credit"`
}

type mbRelease struct {
	ID, Title, Status, Disambiguation string
	Group                             mbGroup    `json:"release-group"`
	Credits                           []mbCredit `json:"artist-credit"`
	alternate                         []string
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
	if err != nil || result.Image != nil {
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
	if !store.ValidMBID(release.Group.ID) || !ordinaryRelease(release) {
		return store.ArtworkResult{}, nil
	}
	var group mbGroup
	ok, err := p.getJSON(ctx, musicBrainz+"release-group/"+release.Group.ID, url.Values{
		"fmt": {"json"}, "inc": {"artist-credits"},
	}, &group)
	if err != nil || !ok || group.ID != release.Group.ID || !ordinaryGroup(group) ||
		!sameName(group.Title, release.Title) || !sameCredits(group.Credits, release.Credits) {
		return store.ArtworkResult{}, err
	}
	result, err = p.cover(ctx, "release-group", group.ID)
	if err != nil || result.Image != nil {
		return result, err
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

func (p *Providers) matchRelease(ctx context.Context, item store.ArtworkSubject) (mbRelease, error) {
	if len(item.Credits) == 0 || len(item.Credits) > 4 {
		return mbRelease{}, nil
	}
	query := []string{"release:" + phrase(item.Name)}
	for _, credit := range item.Credits {
		if sameName(credit, "Various Artists") {
			return mbRelease{}, nil
		}
		query = append(query, "(artistname:"+phrase(credit)+" OR creditname:"+phrase(credit)+")")
	}
	var response struct {
		Count    *int
		Releases []mbRelease
	}
	ok, err := p.getJSON(ctx, musicBrainz+"release", searchQuery(strings.Join(query, " AND ")), &response)
	if err != nil || !ok {
		return mbRelease{}, err
	}
	if response.Count == nil || *response.Count != len(response.Releases) {
		return mbRelease{}, nil
	}
	var match mbRelease
	for _, candidate := range response.Releases {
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
				return mbRelease{}, nil
			}
			if len(match.alternate) < 3 && candidate.ID != match.ID && !slices.Contains(match.alternate, candidate.ID) {
				match.alternate = append(match.alternate, candidate.ID)
			}
			continue
		}
		match = candidate
	}
	if match.ID == "" {
		return match, nil
	}
	for _, credit := range item.Credits {
		id, err := p.findArtist(ctx, credit)
		if err != nil || id == "" || !slices.ContainsFunc(match.Credits, func(known mbCredit) bool {
			return known.Artist.ID == id && (sameName(known.Name, credit) || sameName(known.Artist.Name, credit))
		}) {
			return mbRelease{}, err
		}
	}
	return match, nil
}

func searchQuery(query string) url.Values {
	return url.Values{"query": {query}, "fmt": {"json"}, "limit": {"100"}}
}

func phrase(value string) string {
	return "\"" + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + "\""
}

func sameName(first, second string) bool {
	return first != "" && second != "" && store.ArtworkName(first) == store.ArtworkName(second)
}

func ordinaryRelease(release mbRelease) bool {
	return release.Status == "Official" && release.Disambiguation == "" && ordinaryGroup(release.Group) &&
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

func creditNamesMatch(credits []mbCredit, names []string) bool {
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
