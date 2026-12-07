package artwork

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const musicSearchLimit = 100
const musicQueryBudget = 6000

type musicSearchResult struct {
	Count    *int
	Artists  []mbArtist
	Releases []mbRelease
}

type musicSearchItem struct {
	clause string
	save   func(musicSearchResult)
}

// Search pages have one result limit shared by every clause. A short page
// with a larger total can't establish which requested identities are missing.
func (p *Providers) prefetchMusic(ctx context.Context, resource string, items []musicSearchItem) error {
	var clauses []string
	var size int
	for _, item := range items {
		clause := "(" + item.clause + ")"
		size += len(url.QueryEscape(clause)) + len("+OR+")
		if size > musicQueryBudget {
			break
		}
		clauses = append(clauses, clause)
	}
	for len(clauses) > 1 {
		var result musicSearchResult
		ok, err := p.getJSON(ctx, musicBrainz+resource, searchQuery(strings.Join(clauses, " OR ")), &result)
		if err != nil || !ok {
			var wait *ProviderWait
			if errors.As(err, &wait) || ctx.Err() != nil {
				return err
			}
			// A refused batch can still be resolved with the normal single search.
			return nil
		}
		count := len(result.Artists) + len(result.Releases)
		if result.Count != nil && *result.Count == count {
			for _, item := range items[:len(clauses)] {
				item.save(result)
			}
			return nil
		}
		shorter := len(clauses) / 2
		if result.Count != nil && *result.Count > musicSearchLimit {
			shorter = min(len(clauses)-1, len(clauses)*musicSearchLimit / *result.Count)
		}
		clauses = clauses[:shorter]
	}
	return nil
}

func (p *Providers) prefetchArtists(ctx context.Context, names []string) error {
	seen := make(map[string]bool)
	items := make([]musicSearchItem, 0, min(len(names), musicSearchLimit))
	for _, name := range names {
		key := store.ArtworkName(name)
		if _, cached := p.artists.get(key); cached || key == "" || seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, musicSearchItem{artistQuery(name), func(result musicSearchResult) {
			p.artists.put(key, matchArtistName(name, result.Artists), time.Hour, 4096)
		}})
		if len(items) == musicSearchLimit {
			break
		}
	}
	return p.prefetchMusic(ctx, "artist", items)
}

func (p *Providers) prefetchAlbums(ctx context.Context, jobs []store.ArtworkJob) error {
	seen := make(map[string]bool)
	var items []musicSearchItem
	for _, job := range jobs {
		query := releaseQuery(job.ArtworkSubject)
		if _, cached := p.albums.get(query); cached || store.ValidMBID(job.MBID) || query == "" || seen[query] {
			continue
		}
		seen[query] = true
		items = append(items, musicSearchItem{query, func(result musicSearchResult) {
			p.albums.put(query, chooseRelease(job.ArtworkSubject, result.Releases), time.Hour, 2048)
		}})
	}
	if err := p.prefetchMusic(ctx, "release", items); err != nil {
		return err
	}
	var artists []string
	for _, job := range jobs {
		if release, ok := p.albums.get(releaseQuery(job.ArtworkSubject)); ok && release.ID != "" &&
			!joinedCreditMatches(release.Credits, job.Credits) {
			artists = append(artists, job.Credits...)
		}
	}
	return p.prefetchArtists(ctx, artists)
}

func (q *Queue) prefetch(ctx context.Context, p *Providers, job store.ArtworkJob, now int64, selection store.ArtworkSelection) error {
	if store.ValidMBID(job.MBID) {
		return nil
	}
	if job.Kind == "artist" {
		if _, cached := p.artists.get(store.ArtworkName(job.Name)); cached {
			return nil
		}
		jobs, err := q.db.ArtworkJobs(ctx, now, selection&store.ArtworkArtists, musicSearchLimit)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(jobs))
		for _, candidate := range jobs {
			if !store.ValidMBID(candidate.MBID) {
				names = append(names, candidate.Name)
			}
		}
		return p.prefetchArtists(ctx, names)
	}
	if _, cached := p.albums.get(releaseQuery(job.ArtworkSubject)); cached {
		return nil
	}
	jobs, err := q.db.ArtworkJobs(ctx, now, selection&(store.ArtworkIdentifiedAlbums|store.ArtworkUnidentifiedAlbums), musicSearchLimit)
	if err != nil {
		return err
	}
	return p.prefetchAlbums(ctx, jobs)
}
