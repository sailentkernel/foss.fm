package artwork

import (
	"context"
	"errors"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/store"
)

const missingRetry = 14 * 24 * time.Hour

type resolver interface {
	Resolve(context.Context, store.ArtworkSubject) (store.ArtworkResult, error)
}

type Queue struct {
	db        *store.Store
	providers resolver
	wake      chan struct{}
}

func NewQueue(db *store.Store, providers *Providers) *Queue {
	return &Queue{db: db, providers: providers, wake: make(chan struct{}, 1)}
}

func (q *Queue) Notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) Run(ctx context.Context) {
	for ctx.Err() == nil {
		job, err := q.db.NextArtwork(ctx, time.Now().Unix())
		if err != nil || job == nil {
			q.wait(ctx)
			continue
		}
		result, err := q.providers.Resolve(ctx, job.ArtworkSubject)
		if ctx.Err() != nil {
			return
		}
		state, delay, failures := artworkOutcome(result, err, job.Failures)
		var next *int64
		if delay > 0 {
			at := time.Now().Add(delay).Unix()
			next = &at
		}
		if err := q.db.FinishArtwork(ctx, *job, result, state, next, failures); err != nil {
			q.wait(ctx)
		}
		if state == "retrying" {
			// A provider outage affects other queue entries too. A new lookup
			// must not bypass the provider's cooldown.
			pause(ctx, delay)
		}
	}
}

func artworkOutcome(result store.ArtworkResult, err error, failures int) (string, time.Duration, int) {
	if err == nil {
		if result.Image == nil {
			return "missing", missingRetry, 0
		}
		return "ready", 0, 0
	}
	delay := min(time.Hour, time.Minute<<min(failures, 6))
	var throttle *providerError
	if errors.As(err, &throttle) {
		delay = max(delay, throttle.retryAfter)
	}
	return "retrying", delay, min(failures+1, 7)
}

func (q *Queue) wait(ctx context.Context) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-q.wake:
	case <-timer.C:
	}
}
