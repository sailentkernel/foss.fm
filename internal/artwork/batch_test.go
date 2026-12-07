package artwork

import (
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func TestArtistBatchShrinksWithoutCachingPartialResults(t *testing.T) {
	p := NewProviders()
	p.gap = 0
	var queries []string
	p.http.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		query := req.URL.Query().Get("query")
		queries = append(queries, query)
		body := `{"count":150,"artists":[{"id":"` + otherID + `","name":"Glass Harbor"}]}`
		if !strings.Contains(query, "Third") {
			body = `{"count":3,"artists":[{"id":"` + artistID + `","name":"Glass Harbor"},{"id":"` + groupID + `","name":"North Circuit"},{"id":"` + otherID + `","name":"North Circuit"}]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if err := p.prefetchArtists(t.Context(), []string{"Glass Harbor", "North Circuit", "Third", "Fourth"}); err != nil {
		t.Fatal(err)
	}
	got, err := p.findArtist(t.Context(), "Glass Harbor")
	if err != nil || got != artistID || len(queries) != 2 {
		t.Fatalf("complete batch should supply the verified ID: %q, %v, %v", got, err, queries)
	}
	if ambiguous, ok := p.artists.get("north circuit"); !ok || ambiguous != "" {
		t.Fatalf("ambiguous artist should stay unmatched: %q, %v", ambiguous, ok)
	}
	if _, ok := p.artists.get("third"); ok {
		t.Fatal("an incomplete response must not be cached as a miss")
	}
}

func TestAlbumSearchSharesBatchedMetadataAndArtistVerification(t *testing.T) {
	var calls []string
	releaseSearch, artistSearch := "musicbrainz.org/ws/2/release", "musicbrainz.org/ws/2/artist"
	credits := func(name, id string) []map[string]any {
		return []map[string]any{{"name": name, "artist": map[string]string{"id": id, "name": name}}}
	}
	release := func(id, title, group, artist, aid string) map[string]any {
		return map[string]any{
			"id": id, "title": title, "status": "Official", "artist-credit": credits(artist, aid),
			"release-group": map[string]string{"id": group, "primary-type": "Album"},
		}
	}
	const secondRelease = "0a000000-0000-4000-8000-000000000005"
	p := mockProviders(t, map[string]mockReply{
		releaseSearch: jsonReply(map[string]any{"count": 2, "releases": []map[string]any{
			release(releaseID, "Folded Maps", groupID, "Glass Harbor", artistID),
			release(secondRelease, "Red Tapes", groupID, "North Circuit", otherID),
		}}),
		artistSearch: jsonReply(map[string]any{"count": 2, "artists": []map[string]string{
			{"id": artistID, "name": "Glass Harbor"}, {"id": otherID, "name": "North Circuit"},
		}}),
	}, &calls)
	jobs := []store.ArtworkJob{
		{ArtworkSubject: store.ArtworkSubject{Kind: "album", Name: "Folded Maps", Credits: []string{"Glass Harbor"}}},
		{ArtworkSubject: store.ArtworkSubject{Kind: "album", Name: "Red Tapes", Credits: []string{"North Circuit"}}},
	}
	if err := p.prefetchAlbums(t.Context(), jobs); err != nil {
		t.Fatal(err)
	}
	for i, job := range jobs {
		match, err := p.matchRelease(t.Context(), job.ArtworkSubject)
		if err != nil || match.ID != []string{releaseID, secondRelease}[i] {
			t.Fatalf("incorrect album match %q: %+v, %v", job.Name, match, err)
		}
	}
	if !reflect.DeepEqual(calls, []string{releaseSearch, artistSearch}) {
		t.Fatalf("expected one request per metadata type: %v", calls)
	}
}

func TestBackupArtworkReusesArtistCatalogsDuringMusicBrainzCooldown(t *testing.T) {
	var calls []string
	const secondGroup = "0a000000-0000-4000-8000-000000000006"
	audioSearch := "www.theaudiodb.com/api/v1/json/123/searchalbum.php"
	fanartSearch := "webservice.fanart.tv/v3.2/music/" + artistID
	audioImage := "r2.theaudiodb.com/images/media/album/thumb/first.jpg"
	fanartImage := "assets.fanart.tv/bigpreview/music/explicit/albumcover/second.jpg"
	p := mockProviders(t, map[string]mockReply{
		audioSearch: jsonReply(map[string]any{"album": []audioAlbum{
			{ID: "123", Title: "Folded Maps", Artist: "Glass Harbor", ArtistID: artistID, GroupID: groupID, Thumb: "https://" + audioImage},
			{ID: "456", Title: "Red Tapes", Artist: "Glass Harbor", ArtistID: artistID, GroupID: secondGroup},
			{ID: "789", Title: "Again", Artist: "Glass Harbor", ArtistID: artistID, GroupID: groupID},
		}}),
		audioImage: pngReply(t),
		fanartSearch: jsonReply(map[string]any{"mbid_id": artistID, "albums": []map[string]any{
			{"release_group_id": secondGroup, "albumcover": []fanartCover{{URL: strings.Replace("https://"+fanartImage, "bigpreview", "fanart", 1)}}},
			{"release_group_id": groupID, "albumcover": []fanartCover{{URL: strings.Replace("https://"+fanartImage, "bigpreview", "fanart", 1)}}},
		}}),
		fanartImage: pngReply(t),
	}, &calls)
	p.audioDBKey, p.fanartKey = "123", "test-project-key"
	p.audioDB.minGap = 0
	job := store.ArtworkJob{ArtworkSubject: store.ArtworkSubject{Kind: "album", Name: "Folded Maps", Credits: []string{"Glass Harbor"}}}
	if image, err := p.backupArtwork(t.Context(), job); err != nil || image.Image != nil || len(calls) != 0 {
		t.Fatalf("backup contacted while MusicBrainz was available: %v, %v", image, err)
	}
	p.music.cooldown.Store(&ProviderWait{Host: "musicbrainz.org", Until: time.Now().Add(time.Minute)})
	for _, name := range []string{"Folded Maps", "Red Tapes", "Again"} {
		job.Name = name
		if image, err := p.backupArtwork(t.Context(), job); err != nil || image.Image == nil {
			t.Fatalf("backup lookup for %q: %v, %v", name, image, err)
		}
	}
	if !reflect.DeepEqual(calls, []string{audioSearch, audioImage, fanartSearch, fanartImage, fanartImage}) {
		t.Fatalf("artist catalogs fetched multiple times: %v", calls)
	}
}

func TestArtworkWorkerUsesBackupAfterMusicBrainzRefusesRequest(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InitializeLocalHistory(ctx, store.LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	plays := []store.ListenInput{{Title: "Signal", Artists: []string{"Glass Harbor"}, PlayedAtUnix: now.Unix() - 1}}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]store.ListenInput{plays}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueueLibraryArtwork(ctx, 1, now.Unix()); err != nil {
		t.Fatal(err)
	}
	const primary = "musicbrainz.org/ws/2/artist"
	const backup = "www.theaudiodb.com/api/v1/json/123/search.php"
	const photo = "r2.theaudiodb.com/images/media/artist/thumb/harbor.jpg"
	var calls []string
	p := mockProviders(t, map[string]mockReply{
		primary: {Status: 503},
		backup: jsonReply(map[string]any{"artists": []audioArtist{
			{ID: "123", Name: "Glass Harbor", Thumb: "https://" + photo, License: "CC BY 4.0"},
		}}),
		photo: pngReply(t),
	}, &calls)
	p.audioDBKey, p.audioDB.minGap = "123", 0
	queue := NewQueue(db, p)
	if worked, err := queue.Step(ctx); worked || err == nil || !reflect.DeepEqual(calls, []string{primary}) {
		t.Fatalf("the worker should start at MusicBrainz: %t, %v, %v", worked, err, calls)
	}
	if worked, err := queue.Step(ctx); !worked || err != nil || !reflect.DeepEqual(calls, []string{primary, backup, photo}) {
		t.Fatalf("the same job should fall back while MusicBrainz is cooling down: %t, %v, %v", worked, err, calls)
	}
	batch, err := db.LookupArtwork(ctx, nil, []string{"Glass Harbor"}, now.Unix(), true)
	item := batch.Artists["Glass Harbor"]
	if err != nil || !item.HasImage || item.State != "ready" || item.SourceURL != "https://www.theaudiodb.com/artist/123" ||
		item.LicenseURL != "https://creativecommons.org/licenses/by/4.0/" {
		t.Fatalf("wrong backup photo or attribution: %+v, %v", item, err)
	}
	if worked, err := queue.Step(ctx); worked || err != nil || len(calls) != 3 {
		t.Fatalf("saved photo was rechecked: %t, %v, %v", worked, err, calls)
	}
}
