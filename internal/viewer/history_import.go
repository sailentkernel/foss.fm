package viewer

import (
	"context"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func (v *Viewer) ImportHistory(ctx context.Context, service string, rows [][]store.ListenInput, now time.Time) (store.ImportResult, error) {
	return v.source.DB.ImportLocalHistory(ctx, service, rows, now)
}
