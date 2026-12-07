package store

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestReplaceWindowPreservesMultiplicityAndRollsBack(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "listen.db")
	open := func() *Store {
		t.Helper()
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	db := open()
	if err := db.SaveSource(ctx, SourceIdentity{"http://fixture", "UTC"}, SourceSettings{}, 0); err != nil {
		t.Fatal(err)
	}
	day := time.Unix(0, 0).UTC()
	window := Window{Kind: "initial", From: day, Until: day, Start: 0, End: 100}
	stage := func() {
		t.Helper()
		if err := db.SavePendingWindow(ctx, window); err != nil {
			t.Fatal(err)
		}
	}
	read := func() ListenPage {
		t.Helper()
		result, err := db.ListListens(ctx, ListenQuery{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	one := ListenInput{PlayedAtUnix: 1, Title: "Paper Satellites", Artists: []string{"Glass Harbor"}}
	two := ListenInput{PlayedAtUnix: 1, Title: "Magnet Kites", Artists: []string{"North Circuit"}}
	stage()
	if err := db.CommitWindow(ctx, window, []ListenInput{one, two, one}, 100); err != nil {
		t.Fatal(err)
	}
	initial := read()
	if len(initial.Items) != 3 || initial.Items[0].ID == initial.Items[1].ID {
		t.Fatalf("unexpected initial rows %#v", initial.Items)
	}
	stage()
	if err := db.CommitWindow(ctx, window, []ListenInput{two, one, one}, 101); err != nil {
		t.Fatal(err)
	}
	if got := read(); !reflect.DeepEqual(got, initial) {
		t.Fatalf("replacement changed the page: got %#v, want %#v", got, initial)
	}
	stage()
	invalid := ListenInput{PlayedAtUnix: 2, Title: "Invalid Credit", Artists: []string{"Glass Harbor", "Glass Harbor"}}
	if err := db.CommitWindow(ctx, window, []ListenInput{two, invalid}, 102); err == nil {
		t.Fatal("expected duplicate listen_artists to abort the transaction")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	if got := read(); !reflect.DeepEqual(got, initial) {
		t.Fatalf("rollback changed the page: got %#v, want %#v", got, initial)
	}
	overview, err := db.ReadOverview(ctx, Bounds{0, 100})
	if err != nil || overview.Totals.Plays != 3 || overview.Totals.UniqueTracks != 2 {
		t.Fatalf("rollback changed the lifetime rollup: %+v, %v", overview, err)
	}
	checkpoint, err := db.LoadSyncCheckpoint(ctx)
	if err != nil || checkpoint.Pending == nil || *checkpoint.Pending != window ||
		checkpoint.LastSuccessAt == nil || *checkpoint.LastSuccessAt != 101 {
		t.Fatalf("unexpected checkpoint after rollback %#v %v", checkpoint, err)
	}
}

func TestFloorChangesRetainRowsAndRejectOtherSources(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "listen.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := SourceIdentity{"http://fixture/a", "UTC"}
	save := func(floor int64) {
		t.Helper()
		if err := db.SaveSource(ctx, id, SourceSettings{}, floor); err != nil {
			t.Fatal(err)
		}
	}
	save(0)
	day := time.Unix(0, 0).UTC()
	w := Window{Kind: "initial", From: day, Until: day, Start: 0, End: 100}
	if err := db.SavePendingWindow(ctx, w); err != nil {
		t.Fatal(err)
	}
	if err := db.CommitWindow(ctx, w, []ListenInput{
		{PlayedAtUnix: 10, Title: "Paper Satellites", Artists: []string{"Glass Harbor"}},
		{PlayedAtUnix: 30, Title: "Quiet Relay", Artists: []string{"North Circuit"}},
	}, 100); err != nil {
		t.Fatal(err)
	}
	save(20)
	save(0)
	var retained int
	if err := db.db.QueryRowContext(ctx, "SELECT count(*) FROM listens").Scan(&retained); err != nil || retained != 2 {
		t.Fatalf("floor change discarded cached rows: %d, %v", retained, err)
	}
	page, err := db.ListListens(ctx, ListenQuery{Limit: 10})
	if err != nil || len(page.Items) != 1 || *page.Coverage.From != 20 {
		t.Fatalf("floor incorrectly exposed unscanned rows: %+v, %v", page, err)
	}
	for _, different := range []SourceIdentity{{"http://fixture/b", "UTC"}, {id.URL, "Europe/Helsinki"}} {
		if err := db.SaveSource(ctx, different, SourceSettings{}, 0); err == nil {
			t.Fatal("accepted a source change within an existing database")
		}
	}
}

func TestReadLocalHistoryWithWritesDisabled(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.db.SetMaxOpenConns(1)
	want := LocalSettings{Timezone: "Europe/Helsinki", OnlineArtwork: true}
	if err := db.InitializeLocalHistory(ctx, want); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		t.Fatal(err)
	}
	if saved, err := db.LocalSettings(ctx); err != nil || saved != want {
		t.Fatalf("could not read stored settings: %+v, %v", saved, err)
	}
	if err := db.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := db.LoadHistoryStatus(ctx)
	if err != nil || status.Coverage != (Coverage{}) || status.LastWriteAt != nil {
		t.Fatalf("unexpected empty history status %#v: %v", status, err)
	}
}
