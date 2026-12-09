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
	if saved, exists := p.artists.get(key); exists {
		return saved, nil
	}
	var response struct {
		Count   *int
		Artists []mbArtist
	}
	ok, err := p.getJSON(ctx, musicBrainz+"artist", searchQuery(artistQuery(name)), &response)
	if err != nil || !ok {
		return "", err
	}
	id := ""
	if response.Count != nil && *response.Count == len(response.Artists) {
		id = matchArtistName(name, response.Artists)
	}
	p.artists.put(key, id, time.Hour, 4096)
	return id, nil
}

func artistQuery(name string) string {
	return "artist:" + phrase(name) + " OR alias:" + phrase(name)
}

func matchArtistName(name string, artists []mbArtist) string {
	var id string
	for _, artist := range artists {
		if artist.matches(name) {
			if id != "" || !store.ValidMBID(artist.ID) || artist.ID == variousArtists {
				return ""
			}
			id = artist.ID
		}
	}
	return id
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
	var failures lookupErrors
	id := item.MBID
	if !store.ValidMBID(id) {
		id = item.ResolvedMBID
	}
	match, err := p.findWikiArtist(ctx, item.Name, item.WikidataID, id)
	failures.add(err)
	if match.Ambiguous && id == "" {
		// A second catalog may have only one of these artists. A name match
		// there would still leave the local artist's identity ambiguous.
		return store.ArtworkResult{}, nil
	}
	if id == "" {
		id = match.MBID
	}
	entity := match.ID
	withIdentity := func(image store.ArtworkResult) store.ArtworkResult {
		image.MBID, image.WikidataID = id, entity
		return image
	}
	if match.Filename != "" {
		image, err := p.commonsImage(ctx, match.Filename)
		failures.add(err)
		if image.Image != nil {
			return withIdentity(image), nil
		}
	}
	if p.audioDBKey != "" {
		item.MBID = id
		artist, err := p.findAudioArtist(ctx, item)
		failures.add(err)
		if artist.ID != "" {
			image, err := p.backupImage(ctx, audioThumb(artist.Thumb),
				"https://www.theaudiodb.com/artist/"+artist.ID, "", artist.License)
			failures.add(err)
			if image.Image != nil {
				return withIdentity(image), nil
			}
		}
	}
	if id == "" {
		id, err = p.findArtist(ctx, item.Name)
		failures.add(err)
		if id == "" {
			return withIdentity(store.ArtworkResult{}), failures.retry()
		}
	}
	artist, err := p.artistLinks(ctx, id)
	failures.add(err)
	if artist.ID == "" {
		return withIdentity(store.ArtworkResult{}), failures.retry()
	}

	wikiID, filename := artistArtworkLinks(artist)
	if wikiID != "" && wikiID != entity {
		claims, err := p.wikidataClaims(ctx, wikiID)
		failures.add(err)
		if strings.EqualFold(claims.text("P434"), id) {
			entity = wikiID
			if photo := claims.text("P18"); photo != "" && photo != filename {
				image, err := p.commonsImage(ctx, photo)
				failures.add(err)
				if image.Image != nil {
					return withIdentity(image), nil
				}
			}
		}
	}
	if filename != "" && filename != match.Filename {
		image, err := p.commonsImage(ctx, filename)
		failures.add(err)
		if image.Image != nil {
			return withIdentity(image), nil
		}
	}
	return withIdentity(store.ArtworkResult{}), failures.retry()
}

func (p *Providers) artistLinks(ctx context.Context, id string) (mbArtist, error) {
	if cached, ok := p.artistRelations.get(id); ok {
		return cached, nil
	}
	var artist mbArtist
	ok, err := p.getJSON(ctx, musicBrainz+"artist/"+id, url.Values{"fmt": {"json"}, "inc": {"url-rels"}}, &artist)
	if err != nil {
		return mbArtist{}, err
	}
	if !ok || artist.ID != id {
		artist = mbArtist{}
	}
	p.artistRelations.put(id, artist, time.Hour, 2048)
	return artist, nil
}

func artistArtworkLinks(artist mbArtist) (entity, filename string) {
	var multipleEntities, multipleFiles bool
	for _, rel := range artist.Relations {
		if rel.Ended {
			continue
		}
		switch rel.Type {
		case "wikidata":
			candidate := entityID(rel.URL.Resource)
			if candidate != "" {
				multipleEntities = multipleEntities || entity != "" && entity != candidate
				entity = candidate
			}
		case "image":
			candidate := commonsFilename(rel.URL.Resource)
			if candidate != "" {
				multipleFiles = multipleFiles || filename != "" && filename != candidate
				filename = candidate
			}
		}
	}
	if multipleEntities {
		entity = ""
	}
	if multipleFiles {
		filename = ""
	}
	return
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
	thumb, source := httpsURL(imageURL, "thumb.wikimedia.org", "upload.wikimedia.org"), httpsURL(file.DescriptionURL, "commons.wikimedia.org")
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

func httpsURL(raw string, hosts ...string) string {
	link, err := url.Parse(raw)
	if err != nil || !slices.Contains(hosts, link.Host) || link.User != nil || link.Scheme != "https" {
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
