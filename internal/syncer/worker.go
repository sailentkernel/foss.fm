package syncer

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

type Source interface {
	ServerInfo(context.Context) (maloja.ServerInfo, error)
	ScrobblesPage(context.Context, time.Time, time.Time, int, int) (maloja.Page, error)
}

type Database interface {
	LoadSyncCheckpoint(context.Context) (store.Checkpoint, error)
	BeginSyncAttempt(context.Context, int64) error
	SavePendingWindow(context.Context, store.Window) error
	RecordSyncFailure(context.Context, string) error
	CommitWindow(context.Context, store.Window, []store.ListenInput, int64) error
}

type Snapshot struct {
	ManualQueued  bool
	State         string
	ActiveWindow  *store.Window
	ErrorCode     string
	LastAttemptAt *int64
	RetryAt       *int64
}

type Worker struct {
	db              Database
	source          Source
	zone            *time.Location
	interval        time.Duration
	now             func() time.Time
	wake            chan struct{}
	refreshMetadata func(context.Context, time.Time)

	mu           sync.RWMutex
	snapshot     Snapshot
	manualQueued bool
	retryBlocked bool
}

func New(db Database, source Source, zone *time.Location, interval time.Duration) *Worker {
	return &Worker{db: db, source: source, zone: zone, interval: interval, now: time.Now, wake: make(chan struct{}, 1)}
}

// RequestSync wakes the one worker used for startup, scheduled and manual work.
func (w *Worker) RequestSync() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	backfilling := w.snapshot.ActiveWindow != nil && w.snapshot.ActiveWindow.Kind == "backfill"
	if w.manualQueued || w.retryBlocked || (w.snapshot.State == "syncing" && !backfilling) {
		return false
	}
	w.manualQueued = true
	w.wake <- struct{}{}
	return true
}

// ReadStatus reads the checkpoint and worker state under the same lock used
// to publish status transitions. Network requests never hold this lock.
func (w *Worker) ReadStatus(ctx context.Context) (store.Checkpoint, Snapshot, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	checkpoint, err := w.db.LoadSyncCheckpoint(ctx)
	result := w.snapshot
	result.ManualQueued = w.manualQueued
	if w.manualQueued && !w.retryBlocked {
		result.State = "syncing"
		result.RetryAt = nil
	}
	if result.LastAttemptAt != nil {
		at := *result.LastAttemptAt
		result.LastAttemptAt = &at
	}
	if result.ActiveWindow != nil {
		active := *result.ActiveWindow
		result.ActiveWindow = &active
	}
	return checkpoint, result, err
}

func (w *Worker) setSnapshot(snapshot Snapshot) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.setSnapshotLocked(snapshot)
}

func (w *Worker) setSnapshotLocked(snapshot Snapshot) {
	if snapshot.State == "syncing" {
		snapshot.ErrorCode = w.snapshot.ErrorCode
	}
	if snapshot.LastAttemptAt == nil {
		snapshot.LastAttemptAt = w.snapshot.LastAttemptAt
	}
	w.snapshot = snapshot
}

// ImportFloor resolves the initial floor before the HTTP server starts.
func ImportFloor(now time.Time, zone *time.Location, requested *time.Time) (int64, *int64, error) {
	today := calendar.Date(now, zone)
	defaultDate := today.AddDate(0, 0, -7)
	if !calendar.ValidYear(defaultDate) {
		defaultDate, _ = calendar.ParseDate("0001-01-01")
	}
	floor := calendar.Boundary(defaultDate, zone)
	if requested == nil {
		if !calendar.ValidYear(floor) {
			return 0, nil, errors.New("default import floor falls outside supported UTC years")
		}
		return floor.Unix(), nil, nil
	}
	if requested.After(today) {
		return 0, nil, errors.New("The oldest day to import cannot be after today in the Maloja source timezone.")
	}
	requestedStart := calendar.Boundary(*requested, zone)
	if !calendar.ValidYear(requestedStart) {
		return 0, nil, errors.New("The oldest day to import falls outside the supported UTC years.")
	}
	epoch := requestedStart.Unix()
	return floor.Unix(), &epoch, nil
}

func (w *Worker) window(kind string, from, until time.Time, cutoff int64) store.Window {
	start := calendar.Boundary(from, w.zone).Unix()
	end := min(calendar.Boundary(until.AddDate(0, 0, 1), w.zone).Unix(), cutoff)
	return store.Window{Kind: kind, From: from, Until: until, Start: start, End: end}
}

type forwardJob struct {
	kind       string
	next, last time.Time
	cutoff     int64
	started    time.Time
}

func (w *Worker) poll(checkpoint store.Checkpoint, now time.Time) forwardJob {
	today := calendar.Date(now, w.zone)
	kind, from := "initial", today.AddDate(0, 0, -7)
	if checkpoint.Coverage.To != nil {
		kind = "poll"
		from = today.AddDate(0, 0, -2)
		frontier := calendar.Date(time.Unix(*checkpoint.Coverage.To-1, 0), w.zone)
		if frontier.Before(from) {
			from = frontier
		}
	}
	floor := calendar.Date(time.Unix(checkpoint.ImportStartAt, 0), w.zone)
	if from.Before(floor) {
		from = floor
	}
	// Maloja timestamps are whole seconds. Include plays stamped in the
	// second the poll starts, using the next second as the exclusive edge.
	return forwardJob{kind: kind, next: from, last: today, cutoff: now.Unix() + 1, started: now}
}

func (w *Worker) nextWindow(job *forwardJob) (store.Window, bool) {
	for !job.next.After(job.last) {
		until := job.next.AddDate(0, 0, 6)
		if until.After(job.last) {
			until = job.last
		}
		window := w.window(job.kind, job.next, until, job.cutoff)
		job.next = until.AddDate(0, 0, 1)
		if window.Start < window.End {
			return window, true
		}
	}
	return store.Window{}, false
}

func (w *Worker) backfill(checkpoint store.Checkpoint) (store.Window, bool) {
	if checkpoint.Coverage.From == nil || *checkpoint.Coverage.From <= checkpoint.ImportStartAt {
		return store.Window{}, false
	}
	floor := calendar.Date(time.Unix(checkpoint.ImportStartAt, 0), w.zone)
	until := calendar.Date(time.Unix(*checkpoint.Coverage.From-1, 0), w.zone)
	from := until.AddDate(0, 0, -6)
	if from.Before(floor) {
		from = floor
	}
	return w.window("backfill", from, until, *checkpoint.Coverage.From), true
}

func (w *Worker) Run(ctx context.Context) {
	var nextPoll time.Time
	var job *forwardJob
	var forward, older []store.Window

	checkpoint, err := w.loadWithRetry(ctx)
	if err != nil {
		return
	}
	if checkpoint.Pending != nil {
		if err := w.finishWindows(ctx, []store.Window{*checkpoint.Pending}, true); err != nil {
			return
		}
	}
	for ctx.Err() == nil {
		checkpoint, err := w.loadWithRetry(ctx)
		if err != nil {
			return
		}
		if job == nil && (w.hasManualRequest() || !w.now().Before(nextPoll)) {
			now := w.now()
			w.startPoll()
			job, err = w.beginPoll(ctx, checkpoint, now)
			if err != nil {
				return
			}
			if job == nil {
				nextPoll = now.Add(w.interval)
			}
		}
		if job != nil {
			if len(forward) == 0 {
				if window, ok := w.nextWindow(job); ok {
					forward = []store.Window{window}
				} else {
					nextPoll = job.started.Add(w.interval)
					job = nil
					continue
				}
			}
			if len(forward) != 0 {
				forward, err = w.runNext(ctx, forward, true, false)
				if err != nil {
					return
				}
				continue
			}
		}
		if len(older) == 0 {
			if window, ok := w.backfill(checkpoint); ok {
				older = []store.Window{window}
			}
		}
		if len(older) != 0 {
			older, err = w.runNext(ctx, older, true, true)
			if err != nil {
				return
			}
			continue
		}
		w.finishPoll()
		manual, ok := w.waitForWork(ctx, nextPoll.Sub(w.now()), w.wake)
		if !ok {
			return
		}
		if manual {
			nextPoll = time.Time{}
		}
	}
}

func (w *Worker) loadWithRetry(ctx context.Context) (store.Checkpoint, error) {
	delay := 30 * time.Second
	for {
		checkpoint, err := w.db.LoadSyncCheckpoint(ctx)
		if err == nil || ctx.Err() != nil {
			return checkpoint, err
		}
		if err := w.retry(ctx, storeFailure(), true, &delay); err != nil {
			return checkpoint, ctx.Err()
		}
	}
}

func (w *Worker) finishWindows(ctx context.Context, windows []store.Window, retry bool) error {
	for len(windows) != 0 {
		var err error
		windows, err = w.runNext(ctx, windows, retry, true)
		if err != nil {
			return err
		}
	}
	w.finishPoll()
	return nil
}

// runNext keeps the first window in place across failures. Any sibling from a
// split stays queued ahead of later work, but only the active half is persisted.
func (w *Worker) runNext(ctx context.Context, windows []store.Window, retry, checkReady bool) ([]store.Window, error) {
	delay := 30 * time.Second
	for ctx.Err() == nil {
		err := w.begin(ctx, checkReady)
		checkReady = true
		if err != nil {
			if err := w.retry(ctx, err, retry, &delay); err != nil {
				return nil, err
			}
			continue
		}
		for ctx.Err() == nil {
			current := windows[0]
			err := w.scanWindow(ctx, current)
			if errors.Is(err, errPageCap) && current.From.Before(current.Until) {
				windows = append(w.split(current), windows[1:]...)
				continue
			}
			if err == nil {
				return windows[1:], nil
			}
			if errors.Is(err, errPageCap) {
				err = &maloja.Error{Code: "unstable_window"}
			}
			if err := w.retry(ctx, err, retry, &delay); err != nil {
				return nil, err
			}
			break
		}
	}
	return nil, ctx.Err()
}

func (w *Worker) beginPoll(ctx context.Context, checkpoint store.Checkpoint, now time.Time) (*forwardJob, error) {
	delay := 30 * time.Second
	for ctx.Err() == nil {
		if checkpoint.Coverage.To != nil && now.Unix()+1 < *checkpoint.Coverage.To {
			return nil, nil
		}
		err := w.begin(ctx, true)
		if err == nil {
			if w.refreshMetadata != nil {
				w.refreshMetadata(ctx, now)
				checkpoint, err = w.db.LoadSyncCheckpoint(ctx)
				if err != nil {
					return nil, storeFailure()
				}
			}
			plan := w.poll(checkpoint, now)
			return &plan, nil
		}
		if err := w.retry(ctx, err, true, &delay); err != nil {
			return nil, err
		}
		now = w.now()
	}
	return nil, ctx.Err()
}

func (w *Worker) begin(ctx context.Context, checkReady bool) error {
	at := w.now().Unix()
	if err := w.recordAttempt(ctx, at); err != nil {
		return storeFailure()
	}
	if checkReady {
		_, err := w.source.ServerInfo(ctx)
		return err
	}
	return nil
}

func (w *Worker) recordAttempt(ctx context.Context, at int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.setSnapshotLocked(Snapshot{State: "syncing", LastAttemptAt: &at})
	return w.db.BeginSyncAttempt(ctx, at)
}

func (w *Worker) hasManualRequest() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.manualQueued
}

// Take a manual request only when planning a new forward poll. A wake consumed
// by a retry or backfill must still leave a fresh poll queued.
func (w *Worker) startPoll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.manualQueued = false
	w.setSnapshotLocked(Snapshot{State: "syncing"})
	select {
	case <-w.wake:
	default:
	}
}

func (w *Worker) finishPoll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	state := "idle"
	if w.snapshot.ErrorCode != "" {
		state = "error"
	}
	w.setSnapshotLocked(Snapshot{State: state, ErrorCode: w.snapshot.ErrorCode})
}

func (w *Worker) split(window store.Window) []store.Window {
	dates := int(window.Until.Sub(window.From)/(24*time.Hour)) + 1
	rightStart := window.From.AddDate(0, 0, dates/2)
	left := w.window(window.Kind, window.From, rightStart.AddDate(0, 0, -1), window.End)
	right := w.window(window.Kind, rightStart, window.Until, window.End)
	halves := []store.Window{left, right}
	if window.Kind == "initial" || window.Kind == "backfill" {
		halves[0], halves[1] = halves[1], halves[0]
	}
	valid := halves[:0]
	for _, half := range halves {
		if half.Start < half.End {
			valid = append(valid, half)
		}
	}
	return valid
}

func (w *Worker) retry(ctx context.Context, err error, enabled bool, delay *time.Duration) error {
	if ctx.Err() != nil {
		w.setSnapshot(Snapshot{State: "idle"})
		return ctx.Err()
	}
	failure, pause := w.fail(ctx, err, enabled, *delay)
	if !enabled {
		return failure
	}
	wake := w.wake
	if failure.RetryAfter > 0 {
		wake = nil
	}
	_, ok := w.waitForWork(ctx, pause, wake)
	w.mu.Lock()
	w.retryBlocked = false
	w.mu.Unlock()
	if !ok {
		return ctx.Err()
	}
	*delay = min(2*(*delay), 5*time.Minute)
	return nil
}

func (w *Worker) fail(ctx context.Context, err error, retry bool, delay time.Duration) (*maloja.Error, time.Duration) {
	var failure *maloja.Error
	if !errors.As(err, &failure) {
		failure = &maloja.Error{Code: "upstream_contract"}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.db.RecordSyncFailure(ctx, failure.Code) != nil {
		failure = &maloja.Error{Code: "store_unavailable", RetryAfter: failure.RetryAfter}
	}
	snapshot := Snapshot{State: "error", ErrorCode: failure.Code}
	var pause time.Duration
	if retry {
		pause = max(delay, failure.RetryAfter)
		if failure.Code == "upstream_auth" || failure.Code == "upstream_contract" {
			pause = max(pause, w.interval)
		}
		at := w.now().Add(pause).Unix()
		snapshot.RetryAt = &at
		w.retryBlocked = failure.RetryAfter > 0
	}
	w.setSnapshotLocked(snapshot)
	log.Printf("Maloja sync: %s", failure.Code)
	return failure, pause
}

func storeFailure() error { return &maloja.Error{Code: "store_unavailable"} }

func (w *Worker) waitForWork(ctx context.Context, delay time.Duration, wake <-chan struct{}) (manual, ok bool) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, false
	case <-wake:
		return true, true
	case <-timer.C:
		return false, true
	}
}

// Rescan replaces windows of an already covered source-local date range.
func (w *Worker) Rescan(ctx context.Context, start, end time.Time) error {
	if !start.Before(end) {
		return errors.New("rescan end date must be later than start date")
	}
	startAt, endAt := calendar.Boundary(start, w.zone), calendar.Boundary(end, w.zone)
	if !calendar.ValidYear(startAt) || !calendar.ValidYear(endAt) {
		return errors.New("rescan boundaries fall outside supported UTC years")
	}
	checkpoint, err := w.db.LoadSyncCheckpoint(ctx)
	if err != nil {
		return storeFailure()
	}
	if !checkpoint.Coverage.Includes(startAt.Unix(), endAt.Unix()) {
		return errors.New("rescan range must be wholly within committed coverage")
	}
	if pending := checkpoint.Pending; pending != nil {
		if err := w.finishWindows(ctx, []store.Window{*pending}, false); err != nil {
			return fmt.Errorf("replay pending window: %w", err)
		}
		if pending.Kind == "rescan" && pending.From.Before(end) && !pending.Until.Before(start) {
			if err := w.rescanRange(ctx, start, pending.From); err != nil {
				return err
			}
			start = pending.Until.AddDate(0, 0, 1)
		}
	}
	return w.rescanRange(ctx, start, end)
}

func (w *Worker) rescanRange(ctx context.Context, start, end time.Time) error {
	job := forwardJob{
		kind: "rescan", next: start, last: end.AddDate(0, 0, -1), cutoff: calendar.Boundary(end, w.zone).Unix(),
	}
	for {
		window, ok := w.nextWindow(&job)
		if !ok {
			return ctx.Err()
		}
		if err := w.finishWindows(ctx, []store.Window{window}, false); err != nil {
			return fmt.Errorf("rescan %s through %s: %w", window.From.Format(calendar.DateLayout), window.Until.Format(calendar.DateLayout), err)
		}
	}
}
