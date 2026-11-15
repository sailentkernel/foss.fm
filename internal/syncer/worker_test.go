package syncer

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/maloja"
	"github.com/sailentkernel/maloja-viewer/internal/store"
)

type sourceFunc func(from, until time.Time, page, perPage int) (maloja.Page, error)

func (f sourceFunc) ServerInfo(context.Context) (maloja.ServerInfo, error) {
	return maloja.ServerInfo{Version: "3.2.9"}, nil
}

func (f sourceFunc) ScrobblesPage(_ context.Context, from, until time.Time, page, perPage int) (maloja.Page, error) {
	return f(from, until, page, perPage)
}

func date(t *testing.T, value string) time.Time {
	t.Helper()
	d, err := calendar.ParseDate(value)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func rawRow(at int64, title string, artists ...string) maloja.Scrobble {
	r := maloja.Scrobble{Time: &at}
	r.Track.Title = title
	for _, artist := range artists {
		r.Track.Artists = append(r.Track.Artists, &artist)
	}
	return r
}

func newDatabase(t *testing.T, floor int64) *store.Store {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SaveSource(t.Context(), store.SourceIdentity{URL: "http://fixture", Timezone: "UTC"}, store.SourceSettings{}, floor); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestFailedPageReplaysFixedCutoffAndCorrections(t *testing.T) {
	ctx := t.Context()
	from := date(t, "2026-02-11")
	db := newDatabase(t, from.Unix())
	failure := &maloja.Error{Code: "upstream_unavailable"}
	mode := "initial"
	var calls []int
	cutoff := from.Add(time.Hour).Unix()
	w := New(db, sourceFunc(func(first, last time.Time, page, perPage int) (maloja.Page, error) {
		if first != from || last != from || perPage != pageSize {
			t.Fatalf("unexpected window %s %s size %d", first, last, perPage)
		}
		calls = append(calls, page)
		switch mode {
		case "initial":
			return maloja.Page{List: []maloja.Scrobble{
				rawRow(from.Unix()+2, "Quiet Relay", "Glass Harbor"),
				rawRow(from.Unix()+1, "Paper Satellites", "North Circuit"),
			}}, nil
		case "failure":
			if page == 1 {
				return maloja.Page{}, failure
			}
			rows := make([]maloja.Scrobble, perPage)
			for i := range rows {
				rows[i] = rawRow(cutoff, "Future Fixture", "North Circuit")
			}
			return maloja.Page{List: rows}, nil
		default:
			return maloja.Page{List: []maloja.Scrobble{
				rawRow(cutoff, "Future Fixture", "North Circuit"),
				rawRow(from.Unix()+1, " Paper Satellites (Edit) ", "North Circuit", " Glass Harbor ", "Glass Harbor", " "),
			}}, nil
		}
	}), time.UTC, 5*time.Minute)
	w.now = func() time.Time { return time.Unix(cutoff, 0) }
	old := w.window("initial", from, from, cutoff-10)
	next := w.window("poll", from, from, cutoff)
	if err := w.finishWindows(ctx, []store.Window{old}, false); err != nil {
		t.Fatal(err)
	}
	mode, calls = "failure", nil
	if err := w.finishWindows(ctx, []store.Window{next}, false); !errors.Is(err, failure) || !reflect.DeepEqual(calls, []int{0, 1}) {
		t.Fatalf("expected failure after full page: calls %v, error %v", calls, err)
	}
	saved, failed, err := w.ReadStatus(ctx)
	if err != nil || *saved.Coverage.To != old.End || saved.Pending == nil || *saved.Pending != next ||
		saved.LastError == nil || *saved.LastError != failure.Code || failed.State != "error" {
		t.Fatalf("unexpected failure checkpoint %#v %v", saved, err)
	}
	before, err := db.ListListens(ctx, store.ListenQuery{Limit: 10})
	if err != nil || len(before.Items) != 2 || before.Items[0].Title != "Quiet Relay" {
		t.Fatalf("failed scan changed existing history %#v %v", before, err)
	}
	mode, calls = "retry", nil
	w.now = func() time.Time { return time.Unix(cutoff+30, 0) }
	if err := w.finishWindows(ctx, []store.Window{*saved.Pending}, false); err != nil || !reflect.DeepEqual(calls, []int{0, 0}) {
		t.Fatalf("expected replay from page zero for both scans: calls %v, error %v", calls, err)
	}
	recovered, idle, err := w.ReadStatus(ctx)
	if err != nil || recovered.LastError != nil || *recovered.Coverage.To != cutoff ||
		idle.State != "idle" || idle.ErrorCode != "" || idle.ActiveWindow != nil {
		t.Fatalf("unexpected recovered status %#v %#v: %v", recovered, idle, err)
	}
	after, err := db.ListListens(ctx, store.ListenQuery{Limit: 10})
	if err != nil || len(after.Items) != 1 || *after.Coverage.To != cutoff ||
		after.Items[0].Title != "Paper Satellites (Edit)" ||
		!reflect.DeepEqual(after.Items[0].Artists, []string{"Glass Harbor", "North Circuit"}) {
		t.Fatalf("unexpected replacement %#v %v", after, err)
	}
}

func TestSplitOrdersAndUnstableSingleDate(t *testing.T) {
	from := date(t, "2026-02-11")
	until := from.AddDate(0, 0, 1)
	cutoff := until.AddDate(0, 0, 1).Unix()
	for _, kind := range []string{"initial", "poll"} {
		t.Run(kind, func(t *testing.T) {
			db := newDatabase(t, from.Unix())
			var singles []time.Time
			singleCap := false
			w := New(db, sourceFunc(func(first, last time.Time, page, perPage int) (maloja.Page, error) {
				if first != last || singleCap {
					rows := make([]maloja.Scrobble, perPage)
					for i := range rows {
						rows[i] = rawRow(first.Unix(), "Fixture Row", "Glass Harbor")
					}
					return maloja.Page{List: rows}, nil
				}
				singles = append(singles, first)
				return maloja.Page{List: []maloja.Scrobble{}}, nil
			}), time.UTC, time.Minute)
			window := w.window(kind, from, until, cutoff)
			if err := w.finishWindows(t.Context(), []store.Window{window}, false); err != nil {
				t.Fatal(err)
			}
			first, second := from, until
			if kind == "initial" {
				first, second = until, from
			}
			if !reflect.DeepEqual(singles, []time.Time{first, first, second, second}) {
				t.Fatalf("unexpected order for split %s: %v", kind, singles)
			}
			singleCap = true
			err := w.finishWindows(t.Context(), []store.Window{w.window("poll", from, from, cutoff)}, false)
			var failure *maloja.Error
			if !errors.As(err, &failure) || failure.Code != "unstable_window" {
				t.Fatalf("expected single-date cap error, got %v", err)
			}
		})
	}
}

func TestCatchUpAndOlderRescan(t *testing.T) {
	ctx := t.Context()
	floor, existing, today := date(t, "2026-02-01"), date(t, "2026-02-14"), date(t, "2026-02-25")
	db := newDatabase(t, floor.Unix())
	at := floor.AddDate(0, 0, 1).Unix() + 1
	edited := false
	w := New(db, sourceFunc(func(from, until time.Time, page, size int) (maloja.Page, error) {
		if from.Unix() > at || until.AddDate(0, 0, 1).Unix() <= at {
			return maloja.Page{List: []maloja.Scrobble{}}, nil
		}
		if edited {
			return maloja.Page{List: []maloja.Scrobble{rawRow(at, "Corrected Satellites", "Glass Harbor")}}, nil
		}
		return maloja.Page{List: []maloja.Scrobble{
			rawRow(at+1, "Quiet Relay", "North Circuit"), rawRow(at, "Paper Satellites", "Glass Harbor"),
		}}, nil
	}), time.UTC, time.Minute)
	now := today.Add(time.Hour)
	w.now = func() time.Time { return now }
	initial := w.window("initial", existing.AddDate(0, 0, -6), existing, existing.Add(time.Hour).Unix())
	if err := w.finishWindows(ctx, []store.Window{initial}, false); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := db.LoadSyncCheckpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plan := w.poll(checkpoint, now)
	if plan.next != existing {
		t.Fatalf("gap plan started at %s, expected %s", plan.next, existing)
	}
	for window, ok := w.nextWindow(&plan); ok; window, ok = w.nextWindow(&plan) {
		if err := w.finishWindows(ctx, []store.Window{window}, false); err != nil {
			t.Fatal(err)
		}
	}
	for {
		checkpoint, err = db.LoadSyncCheckpoint(ctx)
		if err != nil {
			t.Fatal(err)
		}
		window, ok := w.backfill(checkpoint)
		if !ok {
			break
		}
		if err := w.finishWindows(ctx, []store.Window{window}, false); err != nil {
			t.Fatal(err)
		}
	}
	if !checkpoint.Coverage.Includes(floor.Unix(), now.Unix()) {
		t.Fatalf("coverage did not close both gaps %#v", checkpoint.Coverage)
	}
	edited = true
	pending := w.window("rescan", floor.AddDate(0, 0, 1), floor.AddDate(0, 0, 1), now.Unix())
	if err := db.SavePendingWindow(ctx, pending); err != nil {
		t.Fatal(err)
	}
	if err := w.Rescan(ctx, floor, floor.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	page, err := db.ListListens(ctx, store.ListenQuery{Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "Corrected Satellites" ||
		!reflect.DeepEqual(checkpoint.Coverage, page.Coverage) {
		t.Fatalf("unexpected older rescan result %#v %v", page, err)
	}
	if err := w.Rescan(ctx, floor.AddDate(0, 0, -1), floor.AddDate(0, 0, 1)); err == nil {
		t.Fatal("expected unscanned date to be rejected")
	}
}
