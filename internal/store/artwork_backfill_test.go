package store

import (
	"bytes"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestQueueLibraryArtworkPreservesOverridesAndBackoff(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.InitializeLocalHistory(ctx, LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	albums := []string{"Local", "Hidden", "Cached", "Missing", "Retrying", "Unseen"}
	const now = 86_500
	due := int64(now)
	var inputs []ListenInput
	for i, album := range albums {
		inputs = append(inputs, ListenInput{Title: album + " song", Album: &album,
			Artists: []string{"Artist One", "Artist Two"}, PlayedAtUnix: now + int64(i)})
	}
	if _, err := s.ImportLocalHistory(ctx, "lastfm", [][]ListenInput{inputs}, time.Unix(now, 0)); err != nil {
		t.Fatal(err)
	}
	listens, err := s.ListListens(ctx, ListenQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, item := range listens.Items {
		ids[*item.Album] = item.ID
	}
	var seen []string
	for _, album := range albums[:5] {
		seen = append(seen, ids[album])
	}
	before, err := s.LookupArtwork(ctx, seen, nil, now-120, false)
	if err != nil {
		t.Fatal(err)
	}
	overrides := map[string]string{"Local": "local", "Hidden": "hidden"}
	localImage := []byte("uploaded image")
	for album, mode := range overrides {
		var image []byte
		if mode == "local" {
			image = localImage
		}
		if updated, err := s.OverrideArtwork(ctx, before.Albums[ids[album]].Key, mode, "", "image/png", image, now); err != nil || !updated {
			t.Fatalf("could not override %s: %v", album, err)
		}
	}
	cachedImage := []byte("cached image")
	retryAt := int64(now + 300)
	for _, test := range []struct {
		album, state string
		image        []byte
		next         *int64
		failures     int
	}{
		{"Cached", "ready", cachedImage, nil, 0},
		{"Missing", "missing", nil, &retryAt, 0},
		{"Retrying", "retrying", nil, &retryAt, 3},
		// A lookup already in flight when the local upload was saved.
		{"Local", "ready", cachedImage, nil, 0},
	} {
		old := before.Albums[ids[test.album]]
		job := ArtworkJob{ArtworkSubject: ArtworkSubject{Key: old.Key}, Revision: old.Revision}
		if err := s.FinishArtwork(ctx, job, ArtworkResult{Image: test.image, MIME: "image/png"}, test.state, test.next, test.failures); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := s.QueueLibraryArtwork(ctx, 1, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		album, mode, state string
		image              []byte
		at                 *int64
	}{
		{"Local", "local", "ready", localImage, nil},
		{"Hidden", "hidden", "missing", nil, nil},
		{"Cached", "auto", "ready", cachedImage, nil},
		{"Missing", "auto", "pending", nil, &due},
		{"Retrying", "auto", "retrying", nil, &retryAt},
		{"Unseen", "auto", "pending", nil, &due},
	} {
		var got Artwork
		var image []byte
		key := artworkSubject("album", test.album, inputs[0].Artists, "", true).Key
		err := s.db.QueryRowContext(ctx, "SELECT mode, state, image, next_attempt FROM artwork WHERE key = ?", key).
			Scan(&got.Mode, &got.State, &image, &got.NextAttempt)
		if err != nil || got.Mode != test.mode || got.State != test.state || !bytes.Equal(image, test.image) ||
			!reflect.DeepEqual(got.NextAttempt, test.at) {
			t.Fatalf("%s changed unexpectedly: %+v, image=%q, err=%v", test.album, got, image, err)
		}
	}
	if got, err := s.ArtworkProgress(ctx, 1); err != nil || got != (ArtworkProgress{Total: 5, Pending: 4, Retrying: 1}) {
		t.Fatalf("unexpected scan progress: %+v, %v", got, err)
	}
	var artists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM artwork WHERE kind = 'artist' AND state = 'pending'").Scan(&artists); err != nil || artists != 2 {
		t.Fatalf("artist credits did not deduplicate: %d, %v", artists, err)
	}
	job, err := s.NextArtwork(ctx, now, ArtworkAll)
	if err != nil || job == nil || job.Kind != "artist" {
		t.Fatalf("most-played items should go first: %v, %v", job, err)
	}
	viewed, err := s.LookupArtwork(ctx, []string{ids["Unseen"], ids["Retrying"]}, nil, now, true)
	if err != nil || viewed.QueueError != nil {
		t.Fatalf("could not prioritize viewed albums: %v, %v", err, viewed.QueueError)
	}
	if retry := viewed.Albums[ids["Retrying"]]; retry.State != "retrying" || !reflect.DeepEqual(retry.NextAttempt, &retryAt) {
		t.Fatalf("viewing the album skipped its provider backoff: %+v", retry)
	}
	job, err = s.NextArtwork(ctx, now, ArtworkAll)
	if err != nil || job == nil || job.Name != "Unseen" {
		t.Fatalf("queued work: %v, %v", job, err)
	}
	if err := s.FinishArtwork(ctx, *job, ArtworkResult{Image: cachedImage, MIME: "image/png"}, "ready", nil, 0); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ArtworkProgress(ctx, 1); err != nil || got != (ArtworkProgress{Total: 5, Ready: 1, Pending: 3, Retrying: 1}) {
		t.Fatalf("scan progress after a download: %+v, %v", got, err)
	}
}

func TestArtworkBatchSkipsSavedArtistEvenWithOldSchedule(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InitializeLocalHistory(ctx, LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	const artist = "Glass Harbor"
	now := time.Now().Unix()
	plays := []ListenInput{{Title: "Signal", Artists: []string{artist}, PlayedAtUnix: now - 1}}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]ListenInput{plays}, time.Unix(now, 0)); err != nil {
		t.Fatal(err)
	}
	view, err := db.LookupArtwork(ctx, nil, []string{artist}, now, true)
	if err != nil || view.QueueError != nil {
		t.Fatalf("queueing artist: %v, %v", err, view.QueueError)
	}
	job := ArtworkJob{ArtworkSubject: ArtworkSubject{Key: view.Artists[artist].Key}, Revision: view.Artists[artist].Revision}
	image := []byte("existing photo")
	if err := db.FinishArtwork(ctx, job, ArtworkResult{Image: image, MIME: "image/png"}, "ready", &now, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.QueueLibraryArtwork(ctx, 1, now); err != nil {
		t.Fatal(err)
	}
	if jobs, err := db.ArtworkJobs(ctx, now, ArtworkArtists, 100); err != nil || len(jobs) != 0 {
		t.Fatalf("saved artist should not be in the batch even with a due timestamp: %v, %v", jobs, err)
	}
	if progress, err := db.ArtworkProgress(ctx, 1); err != nil || progress.Total != 0 {
		t.Fatalf("saved artist should not be in scan progress: %+v, %v", progress, err)
	}
	if saved, _, err := db.ArtworkImage(ctx, job.Key, job.Revision+1); err != nil || !bytes.Equal(saved, image) {
		t.Fatalf("saved artist photo changed: %q, %v", saved, err)
	}
}
