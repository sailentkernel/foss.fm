package artwork

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

type wikiClaim struct {
	Rank     string
	MainSnak struct {
		SnakType  string
		DataValue struct{ Value json.RawMessage }
	}
}

type wikiClaims map[string][]wikiClaim

func (c wikiClaims) text(property string) string {
	for _, rank := range []string{"preferred", "normal"} {
		var value string
		for _, claim := range c[property] {
			if claim.Rank != rank || claim.MainSnak.SnakType != "value" {
				continue
			}
			var candidate string
			if json.Unmarshal(claim.MainSnak.DataValue.Value, &candidate) != nil {
				return ""
			}
			candidate = strings.TrimSpace(candidate)
			if candidate == "" || value != "" && value != candidate {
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

func (c wikiClaims) hasEntity(property string, ids ...string) bool {
	for _, claim := range c[property] {
		if claim.Rank == "deprecated" || claim.MainSnak.SnakType != "value" {
			continue
		}
		var entity struct{ ID string }
		if json.Unmarshal(claim.MainSnak.DataValue.Value, &entity) == nil && slices.Contains(ids, entity.ID) {
			return true
		}
	}
	return false
}

func (c wikiClaims) musicArtist() bool {
	// Musical groups, ensembles, rock bands, duos and orchestras.
	if c.hasEntity("P31", "Q215380", "Q2088357", "Q5741069", "Q9212979", "Q42998") {
		return true
	}
	// A human with a musical occupation such as singer, composer,
	// songwriter, instrumentalist or rapper.
	return c.hasEntity("P31", "Q5") && c.hasEntity("P106",
		"Q639669", "Q177220", "Q36834", "Q753110", "Q488205", "Q2252262", "Q855091", "Q158852", "Q2643890")
}

func (c wikiClaims) musicCatalogID() bool {
	return store.ValidMBID(c.text("P434")) || c.text("P1902") != "" || c.text("P1953") != "" || c.text("P1728") != ""
}

type wikiMatch struct {
	ID, MBID, Filename string
	Ambiguous          bool
}

func wikidataLanguages(name string) []string {
	var languages []string
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) }) {
		languages = append(languages, "ja")
	}
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		languages = append(languages, "zh")
	}
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
		languages = append(languages, "ko")
	}
	if strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) {
		languages = append(languages, "ru")
	}
	return append(languages, "en")
}

func (p *Providers) findWikiArtist(ctx context.Context, name, entity, trustedID string) (wikiMatch, error) {
	if wikidataID.MatchString(entity) {
		claims, err := p.wikidataClaims(ctx, entity)
		if err != nil {
			return wikiMatch{}, err
		}
		if trustedID != "" && strings.EqualFold(claims.text("P434"), trustedID) ||
			trustedID == "" && claims.musicArtist() && claims.musicCatalogID() {
			return wikiIdentity(entity, claims), nil
		}
		// Recheck by name if the saved link disappeared or changed identity.
	}
	key := store.ArtworkName(name) + "\x00" + trustedID
	if match, cached := p.wikiArtists.get(key); cached {
		return match, nil
	}
	if strings.TrimSpace(name) == "" || len(name) > 250 {
		return wikiMatch{}, nil
	}
	ids, incomplete, err := p.wikiCandidates(ctx, name)
	if err != nil {
		return wikiMatch{}, err
	}
	var match wikiMatch
	for batch := range slices.Chunk(ids, 10) {
		entities, err := p.wikidataEntities(ctx, batch)
		if err != nil {
			return wikiMatch{}, err
		}
		for _, id := range batch {
			claims := entities[id].Claims
			if !claims.musicArtist() || trustedID != "" && !strings.EqualFold(claims.text("P434"), trustedID) {
				continue
			}
			if match.ID != "" {
				match = wikiMatch{Ambiguous: true}
				p.wikiArtists.put(key, match, time.Hour, 4096)
				return match, nil
			}
			match = wikiIdentity(id, claims)
			if trustedID == "" && !claims.musicCatalogID() {
				match.Filename = ""
			}
		}
	}
	if match.ID != "" && trustedID == "" && (incomplete || match.Filename == "" && match.MBID == "") {
		match = wikiMatch{}
	}
	p.wikiArtists.put(key, match, time.Hour, 4096)
	return match, nil
}

func (p *Providers) wikiCandidates(ctx context.Context, name string) (ids []string, incomplete bool, err error) {
	for _, language := range wikidataLanguages(name) {
		query := url.Values{
			"action": {"wbsearchentities"}, "type": {"item"}, "search": {name},
			"language": {language}, "uselang": {language}, "limit": {"50"}, "format": {"json"}, "maxlag": {"5"},
		}
		for page := range 2 {
			var response struct {
				Search []struct {
					ID, Label string
					Match     struct{ Text string }
				}
				Continue *int `json:"search-continue"`
			}
			if _, err := p.getJSON(ctx, wikidataAPI, query, &response); err != nil {
				return nil, false, err
			}
			for _, hit := range response.Search {
				if wikidataID.MatchString(hit.ID) && !slices.Contains(ids, hit.ID) &&
					(sameName(hit.Label, name) || sameName(hit.Match.Text, name)) {
					ids = append(ids, hit.ID)
				}
			}
			if response.Continue == nil {
				break
			}
			if page == 1 || len(ids) == 0 {
				incomplete = true
				break
			}
			query.Set("continue", strconv.Itoa(*response.Continue))
		}
	}
	return
}

func wikiIdentity(id string, claims wikiClaims) wikiMatch {
	mbid := strings.ToLower(claims.text("P434"))
	if !store.ValidMBID(mbid) || mbid == variousArtists {
		mbid = ""
	}
	return wikiMatch{ID: id, MBID: mbid, Filename: claims.text("P18")}
}

type wikiEntity struct{ Claims wikiClaims }

func (p *Providers) wikidataEntities(ctx context.Context, ids []string) (map[string]wikiEntity, error) {
	var response struct{ Entities map[string]wikiEntity }
	_, err := p.getJSON(ctx, wikidataAPI, url.Values{
		"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")}, "props": {"claims"}, "format": {"json"}, "maxlag": {"5"},
	}, &response)
	return response.Entities, err
}

func (p *Providers) wikidataClaims(ctx context.Context, id string) (wikiClaims, error) {
	entities, err := p.wikidataEntities(ctx, []string{id})
	return entities[id].Claims, err
}
