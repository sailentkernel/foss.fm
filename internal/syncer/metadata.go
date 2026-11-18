package syncer

import (
	"context"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

// ConfigureMetadata is called before the worker starts. A blank start date
// lets Maloja supply the lower bound; a manually configured floor stays fixed.
func (w *Worker) ConfigureMetadata(db *store.Store, client *maloja.Client, discoverStart bool) {
	w.refreshMetadata = func(ctx context.Context, now time.Time) {
		if discoverStart {
			page, err := client.EarliestPage(ctx)
			if err == nil {
				if len(page.List) > 0 {
					if row, err := normalize(page.List[0]); err == nil && row.PlayedAtUnix <= now.Unix() {
						date := calendar.Date(time.Unix(row.PlayedAtUnix, 0), w.zone)
						floor := calendar.Boundary(date, w.zone)
						if calendar.ValidYear(floor) {
							_ = db.DiscoverImportFloor(ctx, floor.Unix())
						}
					}
				}
			}
		}
		pending, err := db.TrackLengthsPending(ctx)
		if err != nil || !pending {
			return
		}
		tracks, err := client.Tracks(ctx)
		if err != nil {
			return // Retry on the next scheduled sync; metadata must not block history.
		}
		lengths := make([]store.TrackLength, 0, len(tracks))
		for _, track := range tracks {
			// Reuse the same identity normalization as the scrobble importer.
			epoch := now.Unix()
			row, err := normalize(maloja.Scrobble{Time: &epoch, Track: track})
			if err == nil && row.TrackLengthSeconds != nil {
				lengths = append(lengths, store.TrackLength{Title: row.Title, Artists: row.Artists, Seconds: *row.TrackLengthSeconds})
			}
		}
		_ = db.ImportTrackLengths(ctx, lengths)
	}
}
