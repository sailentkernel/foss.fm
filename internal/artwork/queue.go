package artwork

import (
	"context"
	"errors"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const (
	missingRetry    = 3 * 24 * time.Hour
	artistFreshness = 180 * 24 * time.Hour
)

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
	job, err := q.db.NextArtwork(ctx, time.Now().Unix())
	if err != nil || job == nil {
		return false, err
	}
	if p, ok := q.providers.(*Providers); ok && p.listenBrainzToken != "" && job.Kind == "album" && job.MBID == "" {
		job.TrackTitle, job.TrackArtist, err = q.db.ArtworkTrack(ctx, job.ArtworkSubject)
		if err != nil {
			return false, err
		}
	}
	result, err := q.providers.Resolve(ctx, job.ArtworkSubject)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	state, delay, failures := artworkOutcome(result, err, job.Failures)
	if job.Kind == "artist" && state == "ready" {
		delay = artistFreshness
	}
	var next *int64
	if delay > 0 {
		at := time.Now().Add(delay).Unix()
		next = &at
	}
	var issue string
	var wait *ProviderWait
	if state == "retrying" && errors.As(err, &wait) {
		issue = wait.Error()
	}
	return true, q.db.FinishArtwork(ctx, *job, result, state, next, failures, issue)
}

func artworkOutcome(result store.ArtworkResult, err error, failures int) (string, time.Duration, int) {
	if result.Image != nil {
		return "ready", 0, 0
	}
	if err == nil {
		return "missing", missingRetry, 0
	}
	delay := min(time.Hour, time.Minute<<min(failures, 6))
	var throttle *ProviderWait
	if errors.As(err, &throttle) {
		delay = max(time.Second, time.Until(throttle.Until)+time.Second)
	}
	return "retrying", delay, min(failures+1, 7)
}
