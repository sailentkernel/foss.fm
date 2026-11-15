package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

const pageSize, pageLimit = 100, 50

var errPageCap = errors.New("Maloja scan reached the page cap")

func (w *Worker) scanWindow(ctx context.Context, window store.Window) error {
	if err := w.db.SavePendingWindow(ctx, window); err != nil {
		return storeFailure()
	}
	w.setSnapshot(Snapshot{State: "syncing", ActiveWindow: &window})
	first, err := w.scan(ctx, window)
	if err != nil {
		return err
	}
	second, err := w.scan(ctx, window)
	if err != nil {
		return err
	}
	if !maps.Equal(multiset(first), multiset(second)) {
		return &maloja.Error{Code: "unstable_window"}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.db.CommitWindow(ctx, window, first, w.now().Unix()); err != nil {
		return storeFailure()
	}
	w.snapshot.ErrorCode = ""
	w.setSnapshotLocked(Snapshot{State: "syncing"})
	return nil
}

func multiset(rows []store.ListenInput) map[string]int {
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.ScanIdentity()]++
	}
	return counts
}

func (w *Worker) scan(ctx context.Context, window store.Window) ([]store.ListenInput, error) {
	var rows []store.ListenInput
	fullEnd := calendar.Boundary(window.Until.AddDate(0, 0, 1), w.zone).Unix()
	last := fullEnd
	for page := 0; page < pageLimit; page++ {
		result, err := w.source.ScrobblesPage(ctx, window.From, window.Until, page, pageSize)
		if err != nil {
			return nil, err
		}
		for _, item := range result.List {
			row, err := normalize(item)
			if err != nil {
				return nil, err
			}
			at := row.PlayedAtUnix
			if at < window.Start || at >= fullEnd || at > last {
				return nil, &maloja.Error{Code: "upstream_contract"}
			}
			last = at
			if at < window.End {
				rows = append(rows, row)
			}
		}
		if len(result.List) < pageSize {
			return rows, nil
		}
	}
	return nil, errPageCap
}

func normalize(row maloja.Scrobble) (store.ListenInput, error) {
	invalid := &maloja.Error{Code: "upstream_contract"}
	title := strings.TrimSpace(row.Track.Title)
	if row.Time == nil || !calendar.ValidUnix(*row.Time) || title == "" {
		return store.ListenInput{}, invalid
	}
	artists := make([]string, 0, len(row.Track.Artists))
	for _, value := range row.Track.Artists {
		if value == nil {
			return store.ListenInput{}, invalid
		}
		if artist := strings.TrimSpace(*value); artist != "" {
			artists = append(artists, artist)
		}
	}
	if len(artists) == 0 {
		return store.ListenInput{}, invalid
	}
	slices.Sort(artists)
	artists = slices.Compact(artists)
	result := store.ListenInput{PlayedAtUnix: *row.Time, Title: title, Artists: artists, TrackLengthSeconds: trackLength(row.Track)}
	if row.Track.Album != nil {
		if title := strings.TrimSpace(row.Track.Album.Title); title != "" {
			result.Album = &title
			var credits []string
			if json.Unmarshal(row.Track.Album.Artists, &credits) == nil && len(credits) != 0 {
				for i := range credits {
					credits[i] = strings.TrimSpace(credits[i])
				}
				slices.Sort(credits)
				if credits[0] != "" {
					result.AlbumArtists = slices.Compact(credits)
				}
			}
			var id string
			if json.Unmarshal(row.Track.Album.MusicBrainzID, &id) == nil && store.ValidMBID(id) {
				result.ReleaseMBID = strings.ToLower(id)
			}
		}
	}
	if row.Duration != nil && *row.Duration >= 0 {
		result.DurationSeconds = row.Duration
	}
	return result, nil
}

func TestConnection(ctx context.Context, client *maloja.Client) (bool, error) {
	if _, err := client.ServerInfo(ctx); err != nil {
		return false, err
	}
	page, err := client.LatestPage(ctx)
	if err != nil || len(page.List) == 0 {
		return false, err
	}
	_, err = normalize(page.List[0])
	return err == nil, err
}

func trackLength(track maloja.Track) *int64 {
	var length int64
	if json.Unmarshal(track.Length, &length) != nil || length <= 0 {
		return nil
	}
	return &length
}
