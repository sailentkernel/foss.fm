package syncer

import (
	"context"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/store"
)

// ScheduledTurn shares the same durable checkpoints as the dedicated worker.
// Each turn commits up to two forward windows or one older window before
// yielding its slot, so a long import leaves room for other accounts.
func (w *Worker) ScheduledTurn(ctx context.Context, pollDue bool) (polled, backfill bool, err error) {
	defer w.finishPoll()
	checkpoint, err := w.db.LoadSyncCheckpoint(ctx)
	if err != nil {
		return false, false, storeFailure()
	}
	if checkpoint.Pending != nil {
		if err := w.finishWindows(ctx, []store.Window{*checkpoint.Pending}, false); err != nil {
			return false, false, err
		}
		checkpoint, err = w.db.LoadSyncCheckpoint(ctx)
		if err != nil {
			return false, false, storeFailure()
		}
	}

	if pollDue {
		now := w.now()
		if checkpoint.Coverage.To == nil || now.Unix()+1 >= *checkpoint.Coverage.To {
			if err := w.begin(ctx, true); err != nil {
				return false, false, w.retry(ctx, err, false, new(time.Duration))
			}
			if w.refreshMetadata != nil {
				w.refreshMetadata(ctx, now)
				checkpoint, err = w.db.LoadSyncCheckpoint(ctx)
				if err != nil {
					return false, false, storeFailure()
				}
			}
			job := w.poll(checkpoint, now)
			for index := 0; index < 2; index++ {
				window, ok := w.nextWindow(&job)
				if !ok {
					break
				}
				if err := w.finishWindows(ctx, []store.Window{window}, false); err != nil {
					return false, false, err
				}
			}
			if !job.next.After(job.last) {
				return false, false, nil
			}
		}
	} else if window, ok := w.backfill(checkpoint); ok {
		if err := w.finishWindows(ctx, []store.Window{window}, false); err != nil {
			return false, false, err
		}
	}

	checkpoint, err = w.db.LoadSyncCheckpoint(ctx)
	if err != nil {
		return false, false, storeFailure()
	}
	_, backfill = w.backfill(checkpoint)
	return pollDue, backfill, nil
}
