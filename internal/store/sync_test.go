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
	if err := db.InitializeSource(ctx, "http://fixture", "UTC", 0, nil); err != nil {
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
	checkpoint, err := db.LoadSyncCheckpoint(ctx)
	if err != nil || checkpoint.Pending == nil || *checkpoint.Pending != window ||
		checkpoint.LastSuccessAt == nil || *checkpoint.LastSuccessAt != 101 {
		t.Fatalf("unexpected checkpoint after rollback %#v %v", checkpoint, err)
	}
}

func TestFloorCanOnlyMoveEarlierForSameSource(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "listen.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, input := range []struct {
		url, zone                     string
		defaultFloor, requested, want int64
		reject                        bool
	}{
		{"http://fixture/a", "UTC", 10, 0, 10, false},
		{"http://fixture/a", "UTC", 30, 0, 10, false},
		{"http://fixture/a", "UTC", 30, 40, 10, false},
		{"http://fixture/a", "UTC", 30, 5, 5, false},
		{"http://fixture/b", "UTC", 30, 3, 5, true},
		{"http://fixture/a", "Europe/Helsinki", 30, 3, 5, true},
	} {
		var requested *int64
		if input.requested != 0 {
			requested = &input.requested
		}
		err := db.InitializeSource(ctx, input.url, input.zone, input.defaultFloor, requested)
		if (err != nil) != input.reject {
			t.Fatalf("unexpected configured-source result for %v: %v", input, err)
		}
		checkpoint, err := db.LoadSyncCheckpoint(ctx)
		if err != nil || checkpoint.ImportStartAt != input.want {
			t.Fatalf("checkpoint %#v: %v", checkpoint, err)
		}
	}
}

func TestInitializeExistingSourceWithWritesDisabled(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.db.SetMaxOpenConns(1)
	if err := db.InitializeSource(ctx, "http://fixture", "UTC", 10, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		t.Fatal(err)
	}
	later := int64(20)
	if err := db.InitializeSource(ctx, "http://fixture", "UTC", 30, &later); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	checkpoint, err := db.LoadSyncCheckpoint(ctx)
	if err != nil || checkpoint.ImportStartAt != 10 {
		t.Fatalf("unexpected checkpoint %#v: %v", checkpoint, err)
	}
}
