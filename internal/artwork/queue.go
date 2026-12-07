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
	kind := ""
	if p, ok := q.providers.(*Providers); ok {
		album, artist := p.artworkWaits()
		switch {
		case album != nil && artist != nil:
			return false, nil
		case album != nil:
			kind = "artist"
		case artist != nil:
			kind = "album"
		}
	}
	job, err := q.db.NextArtwork(ctx, time.Now().Unix(), kind)
	if err != nil || job == nil {
		return false, err
	}
	result, err := q.providers.Resolve(ctx, job.ArtworkSubject)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var wait *ProviderWait
	if errors.As(err, &wait) && wait.alreadyPaused {
		return false, wait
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

// Schedule defers only the kinds of artwork that need the unavailable provider.
// The account-wide hold also prevents page requests from waking a fully blocked queue.
func (q *Queue) Schedule(ctx context.Context) (due *int64, hold int64, reason string, err error) {
	p, _ := q.providers.(*Providers)
	var album, artist *ProviderWait
	if p != nil {
		album, artist = p.artworkWaits()
	}
	if album == nil && artist == nil {
		due, err = q.db.ArtworkDue(ctx, "")
		return
	}
	for _, entry := range []struct {
		kind string
		wait *ProviderWait
	}{{"album", album}, {"artist", artist}} {
		at, readErr := q.db.ArtworkDue(ctx, entry.kind)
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
	if album != nil && artist != nil && due != nil {
		hold = *due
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
