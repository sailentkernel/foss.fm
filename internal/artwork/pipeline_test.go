package artwork

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const (
	wikidataRoute     = "www.wikidata.org/w/api.php"
	commonsRoute      = "commons.wikimedia.org/w/api.php"
	commonsAsset      = "thumb.wikimedia.org/wikipedia/commons/thumb/b/b3/Artist.jpg/500px-Artist.jpg"
	artistSearchRoute = "musicbrainz.org/ws/2/artist"
	listenBrainzRoute = "api.listenbrainz.org/1/metadata/lookup/"
)

func wikiStatement(value any) map[string]any {
	return map[string]any{"rank": "normal", "mainsnak": map[string]any{
		"snaktype": "value", "datavalue": map[string]any{"value": value},
	}}
}

func wikiMusicEntity(class, id, image string) map[string]any {
	return map[string]any{"claims": map[string]any{
		"P31":  []any{wikiStatement(map[string]any{"id": class})},
		"P434": []any{wikiStatement(id)},
		"P18":  []any{wikiStatement(image)},
	}}
}

func wikiSearchReply(name string, ids ...string) mockReply {
	var hits []any
	for _, id := range ids {
		hits = append(hits, map[string]any{"id": id, "label": "Canonical Name", "match": map[string]any{"text": name, "type": "alias"}})
	}
	return jsonReply(map[string]any{"search": hits})
}

func commonsReply() mockReply {
	return mockReply{Status: 200, Body: []byte(`{"query":{"pages":[{"imageinfo":[{"thumburl":"https://thumb.wikimedia.org/wikipedia/commons/thumb/b/b3/Artist.jpg/500px-Artist.jpg","descriptionurl":"https://commons.wikimedia.org/wiki/File:Artist.jpg","extmetadata":{"Artist":{"value":"<a href=\"/wiki/User:Ada\">Ada</a>"},"LicenseShortName":{"value":"CC BY-SA 4.0"}}}]}]}}`)}
}

func artworkHistory(t *testing.T, path string, now time.Time, plays ...store.ListenInput) *store.Store {
	t.Helper()
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.InitializeLocalHistory(t.Context(), store.LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ImportLocalHistory(t.Context(), "lastfm", [][]store.ListenInput{plays}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueueLibraryArtwork(t.Context(), 1, now.Unix()); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestArtworkScanContinuesDuringMusicBrainzThrottle(t *testing.T) {
	for _, code := range []int{429, 503} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			ctx := t.Context()
			now := time.Now()
			const artist = "宇多田ヒカル"
			album := "Known Edition"
			play := store.ListenInput{Title: "Signal", Artists: []string{artist}, Album: &album,
				ReleaseMBID: releaseID, PlayedAtUnix: now.Unix() - 3}
			blocked := store.ListenInput{Title: "Unknown", Artists: []string{"Needs MusicBrainz"}, PlayedAtUnix: now.Unix() - 2}
			another := store.ListenInput{Title: "Unknown", Artists: []string{"Also unresolved"}, PlayedAtUnix: now.Unix() - 1}
			db := artworkHistory(t, filepath.Join(t.TempDir(), "viewer.db"), now, play, blocked, another)
			if _, err := db.LookupArtwork(ctx, nil, blocked.Artists, now.Unix(), true); err != nil {
				t.Fatal(err)
			}
			front := "coverartarchive.org/release/" + releaseID + "/front-500"
			var calls []string
			p := mockProviders(t, map[string]mockReply{
				artistSearchRoute:                   {Status: code},
				wikidataRoute + "?search=" + artist: wikiSearchReply(artist, "Q123"),
				wikidataRoute:                       jsonReply(map[string]any{"entities": map[string]any{"Q123": wikiMusicEntity("Q215380", artistID, "Artist.jpg")}}),
				commonsRoute:                        commonsReply(),
				commonsAsset:                        pngReply(t),
				front:                               pngReply(t),
			}, &calls)
			q := NewQueue(db, p)
			for range 4 {
				if worked, err := q.Step(ctx); !worked || err != nil {
					t.Fatalf("scan stalled: %t, %v, %v", worked, err, calls)
				}
			}
			if worked, err := q.Step(ctx); worked || err != nil {
				t.Fatalf("provider retry was immediately claimed again: %t, %v", worked, err)
			}
			want := store.ArtworkProgress{Total: 4, Ready: 2, Retrying: 2, WaitingOn: fmt.Sprintf("musicbrainz.org HTTP %d", code)}
			if progress, err := db.ArtworkProgress(ctx, 1); err != nil || progress != want {
				t.Fatalf("unrelated jobs should finish and transient jobs should retry: %+v, %v", progress, err)
			}
			var musicBrainzRequests int
			for _, call := range calls {
				if strings.HasPrefix(call, "musicbrainz.org/") {
					musicBrainzRequests++
				}
			}
			if calls[0] != wikidataRoute || calls[1] != artistSearchRoute || musicBrainzRequests != 1 || !slices.Contains(calls, front) {
				t.Fatalf("expected one MusicBrainz call and an independent archive request: %v", calls)
			}
			view, err := db.LookupArtwork(ctx, nil, []string{artist}, now.Unix(), false)
			image := view.Artists[artist]
			if err != nil || !image.HasImage || image.Credit != "Ada" || image.License != "CC BY-SA 4.0" ||
				image.LicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" || image.SourceURL != "https://commons.wikimedia.org/wiki/File:Artist.jpg" {
				t.Fatalf("artist attribution was not saved: %+v, %v", image, err)
			}
		})
	}
}

func TestWikidataRejectsAmbiguousMusicArtistsEvenWhenOnlyOneHasImage(t *testing.T) {
	const artist = "Glass Harbor"
	var calls []string
	p := mockProviders(t, map[string]mockReply{
		wikidataRoute + "?search=" + artist: wikiSearchReply(artist, "Q123", "Q234"),
		wikidataRoute: jsonReply(map[string]any{"entities": map[string]any{
			"Q123": wikiMusicEntity("Q215380", artistID, "Artist.jpg"),
			"Q234": wikiMusicEntity("Q5741069", otherID, ""),
		}}),
	}, &calls)
	p.audioDBKey = "123"
	result, err := p.Resolve(t.Context(), store.ArtworkSubject{Kind: "artist", Name: artist})
	if err != nil || result.Image != nil || !slices.Equal(calls, []string{wikidataRoute, wikidataRoute}) {
		t.Fatalf("ambiguous artist should never reach media or a weaker match: %+v, %v, %v", result, err, calls)
	}
}

func TestAudioDBArtistLookupRunsAfterWikidataMiss(t *testing.T) {
	const artist = "Glass Harbor"
	const search = "www.theaudiodb.com/api/v1/json/123/search.php"
	const photo = "r2.theaudiodb.com/images/media/artist/thumb/harbor.jpg"
	var calls []string
	p := mockProviders(t, map[string]mockReply{
		search: jsonReply(map[string]any{"artists": []audioArtist{
			{ID: "123", Name: artist, Thumb: "https://" + photo, License: "CC BY 4.0"},
		}}),
		photo: pngReply(t),
	}, &calls)
	p.audioDBKey, p.audioDB.minGap = "123", 0
	result, err := p.Resolve(t.Context(), store.ArtworkSubject{Kind: "artist", Name: artist})
	if err != nil || result.Image == nil || result.SourceURL != "https://www.theaudiodb.com/artist/123" ||
		!slices.Equal(calls, []string{wikidataRoute, search, photo}) {
		t.Fatalf("eligible artist did not get optional artwork during normal operation: %+v, %v, %v", result, err, calls)
	}
}

func TestListenBrainzRequiresMatchingReleaseAndArtistFromHistory(t *testing.T) {
	for _, test := range []struct{ name, release, credit string }{
		{"verified", "First Love", "宇多田ヒカル"},
		{"wrong release", "Compilation", "宇多田ヒカル"},
		{"wrong release credit", "First Love", "Various Artists"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			now := time.Now()
			album := "First Love"
			play := store.ListenInput{Title: "Automatic", Artists: []string{"Track Credit"}, AlbumArtists: []string{"宇多田ヒカル"},
				Album: &album, PlayedAtUnix: now.Unix() - 1}
			db := artworkHistory(t, filepath.Join(t.TempDir(), "viewer.db"), now, play)
			history, err := db.ListListens(ctx, store.ListenQuery{Limit: 5})
			if err != nil {
				t.Fatal(err)
			}
			id := history.Items[0].ID
			if _, err := db.LookupArtwork(ctx, []string{id}, nil, now.Unix(), true); err != nil {
				t.Fatal(err)
			}
			const releaseSearch = "musicbrainz.org/ws/2/release"
			front := "coverartarchive.org/release/" + releaseID + "/front-500"
			var calls []string
			p := mockProviders(t, map[string]mockReply{
				listenBrainzRoute: jsonReply(map[string]any{
					"release_mbid": releaseID, "release_name": test.release, "artist_credit_name": play.Artists[0],
					"recording_name": play.Title, "artist_mbids": []string{artistID},
					"metadata": map[string]any{"release": map[string]string{
						"mbid": releaseID, "name": test.release, "album_artist_name": test.credit, "release_group_mbid": groupID,
					}},
				}),
				front:         pngReply(t),
				releaseSearch: jsonReply(map[string]any{"count": 0}),
			}, &calls)
			p.listenBrainzToken = "test-token"
			transport := p.http.Transport
			p.http.Transport = providerTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Hostname() == "api.listenbrainz.org" {
					query := r.URL.Query()
					if query.Get("recording_name") != play.Title || query.Get("artist_name") != play.Artists[0] || query.Get("release_name") != album {
						t.Errorf("unexpected representative track lookup: %s", r.URL)
					}
				}
				return transport.RoundTrip(r)
			})
			if worked, err := NewQueue(db, p).Step(ctx); !worked || err != nil {
				t.Fatalf("album not processed: %t, %v", worked, err)
			}
			view, err := db.LookupArtwork(ctx, []string{id}, nil, now.Unix(), false)
			good := test.name == "verified"
			next := releaseSearch
			if good {
				next = front
			}
			if err != nil || view.Albums[id].HasImage != good || !slices.Equal(calls, []string{listenBrainzRoute, next}) {
				t.Fatalf("unexpected cover verification: %+v, %v, %v", view, calls, err)
			}
		})
	}
}

func TestArtistPhotoSurvivesFailedRefreshAndRestart(t *testing.T) {
	ctx := t.Context()
	now := time.Now()
	path := filepath.Join(t.TempDir(), "viewer.db")
	const artist = "Glass Harbor"
	db := artworkHistory(t, path, now, store.ListenInput{Title: "Signal", Artists: []string{artist}, PlayedAtUnix: now.Unix() - 1})
	var calls []string
	p := mockProviders(t, map[string]mockReply{
		wikidataRoute + "?search=" + artist: wikiSearchReply(artist, "Q123"),
		wikidataRoute:                       jsonReply(map[string]any{"entities": map[string]any{"Q123": wikiMusicEntity("Q215380", artistID, "Artist.jpg")}}),
		commonsRoute:                        commonsReply(),
		commonsAsset:                        pngReply(t),
	}, &calls)
	if worked, err := NewQueue(db, p).Step(ctx); !worked || err != nil {
		t.Fatalf("initial artist download: %t, %v", worked, err)
	}
	view, err := db.LookupArtwork(ctx, nil, []string{artist}, now.Unix(), true)
	saved := view.Artists[artist]
	if err != nil || saved.NextAttempt == nil || *saved.NextAttempt < now.Add(artistFreshness).Unix() || !saved.HasImage {
		t.Fatalf("successful photo should be fresh for 180 days: %+v, %v", saved, err)
	}
	// Move the scheduled refresh into the past without altering the cached file.
	stale := now.Unix() - 2
	job := store.ArtworkJob{ArtworkSubject: store.ArtworkSubject{Key: saved.Key}, Revision: saved.Revision}
	if err := db.FinishArtwork(ctx, job, store.ArtworkResult{}, "missing", &stale, 0, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls = nil
	p = mockProviders(t, map[string]mockReply{
		wikidataRoute: {Status: 503},
		"musicbrainz.org/ws/2/artist/" + artistID: {Status: 503},
	}, &calls)
	if worked, err := NewQueue(db, p).Step(ctx); !worked || err != nil {
		t.Fatalf("refresh attempt did not finish: %t, %v", worked, err)
	}
	view, err = db.LookupArtwork(ctx, nil, []string{artist}, now.Unix(), false)
	after := view.Artists[artist]
	if err != nil || !after.HasImage || after.State != "ready" || after.Revision != saved.Revision ||
		after.Credit != saved.Credit || after.License != saved.License || after.SourceURL != saved.SourceURL ||
		after.NextAttempt == nil || *after.NextAttempt <= now.Unix() || *after.NextAttempt > now.Add(2*time.Minute).Unix() {
		t.Fatalf("failed refresh changed existing artwork or failed to retry: %+v, %v", after, err)
	}
	data, mime, err := db.ArtworkImage(ctx, saved.Key, saved.Revision)
	if err != nil || mime != "image/png" || !bytes.Equal(data, pngReply(t).Body) ||
		!slices.Equal(calls, []string{wikidataRoute, "musicbrainz.org/ws/2/artist/" + artistID}) {
		t.Fatalf("original photo or verified IDs unavailable after restart: %q, %v, %v", mime, err, calls)
	}
}

func TestListenBrainzUsesRateLimitResetHeader(t *testing.T) {
	p := NewProvidersWithCredentials("", "", "test-token")
	p.gap = 0
	calls := 0
	p.http.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{
			"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset-In": {"120"},
		}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	if _, err := p.fetch(t.Context(), listenBrainzAPI, "application/json", 100); err != nil {
		t.Fatalf("last successful response should still be used: %v", err)
	}
	if _, err := p.fetch(t.Context(), listenBrainzAPI, "application/json", 100); err == nil ||
		time.Until(p.listenBrainz.activeWait().Until) < 119*time.Second || calls != 1 {
		t.Fatalf("ListenBrainz window was ignored: calls=%d, %v", calls, err)
	}
}
