package artwork

import (
	"context"
	"errors"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const missingRetry = 14 * 24 * time.Hour

type resolver interface {
	Resolve(context.Context, store.ArtworkSubject) (store.ArtworkResult, error)
}

type Queue struct {
	db        *store.Store
	providers resolver
}

func NewQueue(db *store.Store, providers *Providers) *Queue {
	return &Queue{db: db, providers: providers}
}

func (q *Queue) Step(ctx context.Context) (bool, error) {
	selection := store.ArtworkAll
	p, _ := q.providers.(*Providers)
	var musicWait *ProviderWait
	if p != nil {
		music, groups := p.artworkWaits()
		musicWait = music
		selection = 0
		for _, group := range groups {
			if group.wait == nil {
				selection |= group.selection
			}
		}
	}
	now := time.Now().Unix()
	var job *store.ArtworkJob
	var err error
	if selection != 0 {
		job, err = q.db.NextArtwork(ctx, now, selection)
	}
	if err == nil && job == nil && musicWait != nil && !musicWait.quickRetry {
		job, err = q.nextFanartJob(ctx, p, now)
	}
	if err != nil || job == nil {
		return false, err
	}
	var result store.ArtworkResult
	if musicWait != nil {
		release := job.MBID
		if !store.ValidMBID(release) {
			release = job.MatchedReleaseID
		}
		if job.Kind == "album" && store.ValidMBID(release) && p.archive.activeWait() == nil {
			result, err = p.cover(ctx, "release", release)
		}
		if result.Image == nil && ctx.Err() == nil {
			backup, backupErr := p.backupArtwork(ctx, *job)
			if backup.Image != nil {
				result, err = backup, backupErr
			}
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if result.Image == nil {
			// Give primary metadata and edition lookups another turn after the outage.
			return true, q.db.DeferArtwork(ctx, *job, musicWait.Until.Unix()+1, "")
		}
	} else {
		if p != nil {
			if err := q.prefetch(ctx, p, *job, now, selection); err != nil {
				return false, err
			}
		}
		result, err = q.providers.Resolve(ctx, job.ArtworkSubject)
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var wait *ProviderWait
	if errors.As(err, &wait) && wait.Host == "musicbrainz.org" {
		return false, wait
	}
	if wait != nil && wait.alreadyPaused {
		if job.Kind == "album" && result.MBID != "" {
			if err := q.db.DeferArtwork(ctx, *job, wait.Until.Unix()+1, result.MBID); err != nil {
				return false, err
			}
		}
		return false, wait
	}
	if job.Kind == "album" && err != nil && result.MBID == "" {
		result.MBID = job.MatchedReleaseID
	}
	state, delay, failures := artworkOutcome(result, err, job.Failures)
	var next *int64
	if delay > 0 {
		at := time.Now().Add(delay).Unix()
		next = &at
	}
	if err := q.db.FinishArtwork(ctx, *job, result, state, next, failures); err != nil {
		return false, err
	}
	if wait != nil {
		return true, wait
	}
	return true, nil
}

// Fanart.tv can serve candidates already identified during a previous primary
// lookup, even when TheAudioDB is disabled or temporarily unavailable.
func (q *Queue) nextFanartJob(ctx context.Context, p *Providers, now int64) (*store.ArtworkJob, error) {
	if p.fanartKey == "" || p.fanart.activeWait() != nil {
		return nil, nil
	}
	jobs, err := q.db.ArtworkJobs(ctx, now, store.ArtworkIdentifiedAlbums|store.ArtworkUnidentifiedAlbums, musicSearchLimit)
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		artist, group := p.verifiedFanartIDs(job)
		if store.ValidMBID(artist) && store.ValidMBID(group) {
			return &job, nil
		}
	}
	return nil, nil
}

// Schedule defers only the artwork lookups that need an unavailable provider.
// The account-wide hold also prevents page requests from waking a fully blocked queue.
func (q *Queue) Schedule(ctx context.Context) (due *int64, hold int64, reason string, err error) {
	p, _ := q.providers.(*Providers)
	if p == nil {
		due, err = q.db.ArtworkDue(ctx, store.ArtworkAll)
		return
	}
	musicWait, groups := p.artworkWaits()
	if groups[0].wait == nil && groups[1].wait == nil && groups[2].wait == nil {
		due, err = q.db.ArtworkDue(ctx, store.ArtworkAll)
		if musicWait != nil && due != nil {
			reason = musicWait.Error()
		}
		return
	}
	var available bool
	for _, entry := range groups {
		if entry.wait == nil {
			available = true
		} else {
			until := entry.wait.Until.Unix() + 1
			if hold == 0 || until < hold {
				hold = until
			}
		}
		at, readErr := q.db.ArtworkDue(ctx, entry.selection)
		if readErr != nil {
			return nil, 0, "", readErr
		}
		if at == nil {
			continue
		}
		if entry.wait != nil {
			*at = max(*at, entry.wait.Until.Unix()+1)
			reason = entry.wait.Error()
		}
		if due == nil || *at < *due {
			due = at
		}
	}
	if available || due == nil {
		hold = 0
	}
	if musicWait != nil && !musicWait.quickRetry {
		now := time.Now().Unix()
		if due == nil || *due > now {
			job, err := q.nextFanartJob(ctx, p, now)
			if err != nil {
				return nil, 0, "", err
			}
			if job != nil {
				due, hold, reason = &now, 0, musicWait.Error()
			}
		}
	}
	return
}

func artworkOutcome(result store.ArtworkResult, err error, failures int) (string, time.Duration, int) {
	if err == nil {
		if result.Image == nil {
			return "missing", missingRetry, 0
		}
		return "ready", 0, 0
	}
	delay := min(time.Hour, time.Minute<<min(failures, 6))
	var throttle *ProviderWait
	if errors.As(err, &throttle) {
		delay = max(delay, time.Until(throttle.Until))
	}
	return "retrying", delay, min(failures+1, 7)
}
