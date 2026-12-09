package store

import (
	"bytes"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSavedArtworkSurvivesFailedQueueWriteAndHistoryQuota(t *testing.T) {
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
	localAlbum, fetchedAlbum := "Local Album", "Fetched Album"
	plays := []ListenInput{
		{Title: "Local track", Album: &localAlbum, Artists: []string{"Local artist"}, PlayedAtUnix: now.Unix() - 150},
		{Title: "Fetched track", Album: &fetchedAlbum, Artists: []string{"Fetched artist"}, PlayedAtUnix: now.Unix() - 151},
	}
	var artistNames []string
	for i := range 40 {
		name := strings.Repeat("x", 700) + strconv.Itoa(i)
		artistNames = append(artistNames, name)
		plays = append(plays, ListenInput{Title: "Track", Artists: []string{name}, PlayedAtUnix: now.Unix() - int64(i)})
	}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]ListenInput{plays}, now); err != nil {
		t.Fatal(err)
	}
	listens, err := db.ListListens(ctx, ListenQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, listen := range listens.Items {
		if listen.Album != nil {
			ids[*listen.Album] = listen.ID
		}
	}
	localID, fetchedID := ids[localAlbum], ids[fetchedAlbum]
	albums := []string{localID, fetchedID}
	dormant, err := db.LookupArtwork(ctx, albums, nil, now.Unix(), false)
	if item := dormant.Albums[fetchedID]; err != nil || dormant.QueueError != nil || item.State != "missing" || item.NextAttempt != nil {
		t.Fatalf("offline lookup should create a dormant reference: %+v, %v, %v", item, dormant.QueueError, err)
	}
	localImage := []byte("my uploaded cover")
	if updated, err := db.OverrideArtwork(ctx, dormant.Albums[localID].Key, "local", "", "image/png", localImage, now.Unix()); err != nil || !updated {
		t.Fatalf("saving the local cover: %v", err)
	}
	queued, err := db.LookupArtwork(ctx, albums, nil, now.Unix(), true)
	if item := queued.Albums[fetchedID]; err != nil || queued.QueueError != nil || item.State != "pending" || item.NextAttempt == nil {
		t.Fatalf("online lookup should queue the dormant reference: %+v, %v, %v", item, queued.QueueError, err)
	}
	var pages, pageSize int
	if err := db.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if err := db.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		t.Fatal(err)
	}
	db.capacity = pages * pageSize
	batch, err := db.LookupArtwork(ctx, albums, artistNames, now.Unix(), true)
	if err != nil || !errors.Is(batch.QueueError, ErrStorageLimit) || !batch.Albums[localID].HasImage {
		t.Fatalf("failed queue write should preserve the saved cover: %+v, %v, %v", batch.Albums, batch.QueueError, err)
	}
	pending := batch.Albums[fetchedID]
	job := ArtworkJob{ArtworkSubject: ArtworkSubject{Key: pending.Key}, Revision: pending.Revision}
	image := bytes.Repeat([]byte{0x9f}, 128<<10)
	if err := db.FinishArtwork(ctx, job, ArtworkResult{Image: image, MIME: "image/png"}, "ready", nil, 0, ""); err != nil {
		t.Fatalf("saving artwork at the history quota: %v", err)
	}
	saved, err := db.LookupArtwork(ctx, albums, nil, now.Unix(), true)
	if err != nil || saved.QueueError != nil {
		t.Fatalf("looking up saved artwork: %v, %v", saved.QueueError, err)
	}
	for id, expected := range map[string][]byte{localID: localImage, fetchedID: image} {
		item := saved.Albums[id]
		data, mime, err := db.ArtworkImage(ctx, item.Key, item.Revision)
		if err != nil || mime != "image/png" || !bytes.Equal(data, expected) {
			t.Fatalf("artwork %s: saved %d bytes, want %d, error %v", id, len(data), len(expected), err)
		}
	}
}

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
