package artwork

import (
	"context"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

var (
	wikidataID = regexp.MustCompile(`^Q[1-9][0-9]*$`)
	creditTag  = regexp.MustCompile(`<[^>]*>`)
	ccLicense  = regexp.MustCompile(`^CC (BY|BY-SA) (1\.0|2\.0|2\.5|3\.0|4\.0)$`)
)

func (a mbArtist) matches(name string) bool {
	return sameName(a.Name, name) || slices.ContainsFunc(a.Aliases, func(alias struct{ Name string }) bool {
		return sameName(alias.Name, name)
	})
}

func (p *Providers) findArtist(ctx context.Context, name string) (string, error) {
	key := store.ArtworkName(name)
	p.cacheMu.Lock()
	saved, exists := p.artists[key]
	p.cacheMu.Unlock()
	if exists && time.Now().Before(saved.until) {
		return saved.id, nil
	}
	var response struct {
		Count   *int
		Artists []mbArtist
	}
	ok, err := p.getJSON(ctx, musicBrainz+"artist", searchQuery("artist:"+phrase(name)+" OR alias:"+phrase(name)), &response)
	if err != nil || !ok {
		return "", err
	}
	var id string
	if response.Count != nil && *response.Count == len(response.Artists) {
		for _, item := range response.Artists {
			if !item.matches(name) {
				continue
			}
			if id != "" || !store.ValidMBID(item.ID) || item.ID == variousArtists {
				id = ""
				break
			}
			id = item.ID
		}
	}
	p.cacheMu.Lock()
	if len(p.artists) >= 512 {
		clear(p.artists)
	}
	p.artists[key] = artistMatch{id: id, until: time.Now().Add(time.Hour)}
	p.cacheMu.Unlock()
	return id, nil
}

// ArtistGenres returns positively voted MusicBrainz genres for an unambiguous artist.
func (p *Providers) ArtistGenres(ctx context.Context, name string) ([]string, error) {
	genres := make([]string, 0, 5)
	id, err := p.findArtist(ctx, name)
	if err != nil || id == "" {
		return genres, err
	}
	var artist struct {
		mbArtist
		Genres []struct {
			Name  string
			Count int
		}
	}
	ok, err := p.getJSON(ctx, musicBrainz+"artist/"+id, url.Values{"fmt": {"json"}, "inc": {"genres+aliases"}}, &artist)
	if err != nil || !ok || artist.ID != id || !artist.matches(name) {
		return genres, err
	}
	sort.Slice(artist.Genres, func(i, j int) bool {
		a, b := artist.Genres[i], artist.Genres[j]
		return a.Count > b.Count || a.Count == b.Count && a.Name < b.Name
	})
	seen := map[string]bool{}
	for _, tag := range artist.Genres {
		genre := strings.ToLower(strings.TrimSpace(tag.Name))
		if tag.Count <= 0 || genre == "" || len(genre) > 100 || seen[genre] {
			continue
		}
		seen[genre] = true
		genres = append(genres, genre)
		if len(genres) == cap(genres) {
			break
		}
	}
	return genres, nil
}

func (p *Providers) artist(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	id := item.MBID
	if !store.ValidMBID(id) {
		var err error
		id, err = p.findArtist(ctx, item.Name)
		if err != nil || id == "" {
			return store.ArtworkResult{}, err
		}
	}
	var artist mbArtist
	ok, err := p.getJSON(ctx, musicBrainz+"artist/"+id, url.Values{"fmt": {"json"}, "inc": {"url-rels+aliases"}}, &artist)
	if err != nil || !ok || artist.ID != id || (item.MBID == "" && !artist.matches(item.Name)) {
		return store.ArtworkResult{}, err
	}
	var entity string
	for _, rel := range artist.Relations {
		if rel.Type != "wikidata" || rel.Ended {
			continue
		}
		candidate := entityID(rel.URL.Resource)
		if candidate == "" || (entity != "" && entity != candidate) {
			return store.ArtworkResult{}, nil
		}
		entity = candidate
	}
	var filename string
	if entity != "" {
		filename, err = p.wikidataImage(ctx, entity, id)
		if err != nil {
			return store.ArtworkResult{}, err
		}
	}
	if filename == "" {
		for _, rel := range artist.Relations {
			if rel.Type != "image" || rel.Ended {
				continue
			}
			candidate := commonsFilename(rel.URL.Resource)
			if candidate != "" {
				if filename != "" && filename != candidate {
					return store.ArtworkResult{}, nil
				}
				filename = candidate
			}
		}
	}
	if filename == "" {
		return store.ArtworkResult{}, nil
	}
	result, err := p.commonsImage(ctx, filename)
	if result.Image != nil {
		result.MBID = id
	}
	return result, err
}

// A MusicBrainz image relationship supplies identity. Commons still
// supplies the file, the license and the attribution for that exact image.
func commonsFilename(raw string) string {
	link, err := url.Parse(raw)
	if err != nil || link.User != nil || (link.Scheme != "https" && link.Scheme != "http") {
		return ""
	}
	var filename string
	switch link.Host {
	case "commons.wikimedia.org":
		for _, prefix := range []string{"/wiki/File:", "/wiki/Special:FilePath/"} {
			if name, ok := strings.CutPrefix(link.Path, prefix); ok {
				filename = name
				break
			}
		}
	case "upload.wikimedia.org":
		if parts := strings.Split(link.Path, "/"); len(parts) == 6 && parts[1] == "wikipedia" &&
			parts[2] == "commons" && len(parts[3]) == 1 && len(parts[4]) == 2 {
			filename = path.Base(link.Path)
		}
	}
	if strings.ContainsAny(filename, "/#") {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(filename, "_", " "))
}

func entityID(raw string) string {
	link, err := url.Parse(raw)
	if err != nil || link.User != nil || (link.Scheme != "http" && link.Scheme != "https") ||
		(link.Host != "www.wikidata.org" && link.Host != "wikidata.org") {
		return ""
	}
	parts := strings.Split(link.Path, "/")
	if len(parts) != 3 || (parts[1] != "wiki" && parts[1] != "entity") || !wikidataID.MatchString(parts[2]) {
		return ""
	}
	return parts[2]
}

type claim struct {
	Rank     string
	MainSnak struct {
		SnakType  string
		DataValue struct {
			Value string
		}
	}
}

func bestClaim(claims []claim) string {
	for _, rank := range []string{"preferred", "normal"} {
		var value string
		for _, c := range claims {
			if c.Rank != rank || c.MainSnak.SnakType != "value" {
				continue
			}
			candidate := strings.TrimSpace(c.MainSnak.DataValue.Value)
			if candidate == "" || (value != "" && value != candidate) {
				return ""
			}
			value = candidate
		}
		if value != "" {
			return value
		}
	}
	return ""
}

func (p *Providers) wikidataImage(ctx context.Context, entity, id string) (string, error) {
	// The entity may contain structured data values in unrelated claims.
	// Decode only the two string-valued claims used for artist artwork.
	var response struct {
		Entities map[string]struct {
			Claims struct {
				ArtistID []claim `json:"P434"`
				Image    []claim `json:"P18"`
			}
		}
	}
	ok, err := p.getJSON(ctx, wikidataAPI, url.Values{
		"action": {"wbgetentities"}, "ids": {entity}, "props": {"claims"}, "format": {"json"}, "maxlag": {"5"},
	}, &response)
	if err != nil || !ok {
		return "", err
	}
	item := response.Entities[entity]
	if !strings.EqualFold(bestClaim(item.Claims.ArtistID), id) {
		return "", nil
	}
	return bestClaim(item.Claims.Image), nil
}

type commonsFile struct {
	URL, ThumbURL, DescriptionURL string
	ExtMetadata                   map[string]struct{ Value string }
}

func (p *Providers) commonsImage(ctx context.Context, filename string) (store.ArtworkResult, error) {
	var response struct {
		Query struct {
			Pages []struct {
				ImageInfo []commonsFile
			}
		}
	}
	ok, err := p.getJSON(ctx, commonsAPI, url.Values{
		"action": {"query"}, "titles": {"File:" + filename}, "prop": {"imageinfo"}, "iiprop": {"url|extmetadata"},
		"iiurlwidth": {"500"}, "iiextmetadatafilter": {"Artist|Attribution|LicenseShortName|LicenseUrl"},
		"format": {"json"}, "formatversion": {"2"}, "maxlag": {"5"},
	}, &response)
	if err != nil || !ok || len(response.Query.Pages) != 1 || len(response.Query.Pages[0].ImageInfo) != 1 {
		return store.ArtworkResult{}, err
	}
	file := response.Query.Pages[0].ImageInfo[0]
	imageURL := file.ThumbURL
	if imageURL == "" {
		imageURL = file.URL
	}
	thumb, source := httpsURL(imageURL, "upload.wikimedia.org"), httpsURL(file.DescriptionURL, "commons.wikimedia.org")
	credit := creditText(file.ExtMetadata["Attribution"].Value)
	if credit == "" {
		credit = creditText(file.ExtMetadata["Artist"].Value)
	}
	license := creditText(file.ExtMetadata["LicenseShortName"].Value)
	licenseURL, needsCredit := commonsLicense(license)
	if thumb == "" || source == "" || licenseURL == "" || (needsCredit && credit == "") || len(credit) > 1000 {
		return store.ArtworkResult{}, nil
	}
	if supplied := strings.TrimSpace(file.ExtMetadata["LicenseUrl"].Value); supplied != "" {
		supplied = "https://" + strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(supplied, "http://"), "https://"), "//")
		supplied = httpsURL(supplied, "creativecommons.org")
		if supplied != strings.TrimSuffix(licenseURL, "/") && !strings.HasPrefix(supplied, licenseURL) {
			return store.ArtworkResult{}, nil
		}
		licenseURL = supplied
	}
	image, mime, err := p.image(ctx, thumb)
	if err != nil || mime == "" {
		return store.ArtworkResult{}, err
	}
	return store.ArtworkResult{Image: image, MIME: mime, Credit: credit, License: license, LicenseURL: licenseURL, SourceURL: source}, nil
}

func httpsURL(raw, host string) string {
	link, err := url.Parse(raw)
	if err != nil || link.Host != host || link.User != nil || link.Scheme != "https" {
		return ""
	}
	return link.String()
}

func commonsLicense(license string) (link string, needsCredit bool) {
	if match := ccLicense.FindStringSubmatch(license); match != nil {
		return "https://creativecommons.org/licenses/" + strings.ToLower(match[1]) + "/" + match[2] + "/", true
	}
	switch strings.ToLower(license) {
	case "cc0", "cc0 1.0":
		return "https://creativecommons.org/publicdomain/zero/1.0/", false
	case "public domain", "pdm":
		return "https://creativecommons.org/publicdomain/mark/1.0/", false
	}
	return "", false
}

func creditText(value string) string {
	return strings.Join(strings.Fields(html.UnescapeString(creditTag.ReplaceAllString(value, " "))), " ")
}
