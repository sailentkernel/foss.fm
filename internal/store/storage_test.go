package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryQuotaRejectsImportsAndReceiverWritesAtomically(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.InitializeLocalHistory(ctx, LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	saved := ListenInput{PlayedAtUnix: now.Unix() - 10, Title: "Existing Track", Artists: []string{"Fixture Artist"}}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]ListenInput{{saved}}, now); err != nil {
		t.Fatal(err)
	}
	var pages, pageSize int
	if err := db.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if err := db.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		t.Fatal(err)
	}
	db.capacity = pages * pageSize
	small := ListenInput{PlayedAtUnix: now.Unix() - 5, Title: "Another Track", Artists: saved.Artists}
	large := ListenInput{PlayedAtUnix: now.Unix(), Title: strings.Repeat("x", 4096), Artists: saved.Artists}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]ListenInput{{small, large}}, now); !errors.Is(err, ErrStorageLimit) {
		t.Fatalf("import error = %v, want storage limit", err)
	}
	if err := db.SubmitListens(ctx, []ListenBrainzListen{
		{ListenInput: small, RecordingKey: small.Title, Metadata: []byte("{}")},
		{ListenInput: large, RecordingKey: large.Title, Metadata: []byte("{}")},
	}, now); !errors.Is(err, ErrStorageLimit) {
		t.Fatalf("receiver error = %v, want storage limit", err)
	}
	history, err := db.ListListens(ctx, ListenQuery{Limit: 10})
	if err != nil || len(history.Items) != 1 || history.Items[0].Title != saved.Title {
		t.Fatalf("rejected writes changed history: %+v, %v", history.Items, err)
	}
	db.capacity = historyCapacity
	if got, err := db.ImportLocalHistory(ctx, "lastfm", [][]ListenInput{{small, large}}, now); err != nil || got.Added != 2 {
		t.Fatalf("retry after storage becomes available: %+v, %v", got, err)
	}
}
