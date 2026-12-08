package artwork

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const (
	releaseID = "0a000000-0000-4000-8000-000000000001"
	groupID   = "0a000000-0000-4000-8000-000000000002"
	artistID  = "0a000000-0000-4000-8000-000000000003"
	otherID   = "0a000000-0000-4000-8000-000000000004"
)

type providerTransport func(*http.Request) (*http.Response, error)

func (f providerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type mockReply struct {
	Status   int
	Body     []byte
	Location string
}

func jsonReply(value any) mockReply {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return mockReply{Status: 200, Body: data}
}

func pngReply(t *testing.T) mockReply {
	t.Helper()
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return mockReply{Status: 200, Body: pixels.Bytes()}
}

func mockProviders(t *testing.T, replies map[string]mockReply, calls *[]string) *Providers {
	t.Helper()
	p := NewProviders()
	p.gap = 0
	p.http.Transport = providerTransport(func(r *http.Request) (*http.Response, error) {
		route := r.URL.Host + r.URL.Path
		*calls = append(*calls, route)
		if r.Method != "GET" || r.URL.Scheme != "https" || r.Header.Get("User-Agent") != userAgent ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
			t.Errorf("unexpected provider request metadata for %s", route)
		}
		reply, ok := replies[route]
		if !ok {
			t.Errorf("unexpected provider route %s", route)
			reply.Status = 404
		}
		headers := make(http.Header)
		if reply.Location != "" {
			headers.Set("Location", reply.Location)
		}
		return &http.Response{StatusCode: reply.Status, Header: headers, Body: io.NopCloser(bytes.NewReader(reply.Body))}, nil
	})
	return p
}

func TestKnownAlbumUsesReleaseFront(t *testing.T) {
	var calls []string
	front := "coverartarchive.org/release/" + releaseID + "/front-500"
	asset := "ia800123.us.archive.org/thumb.jpg"
	p := mockProviders(t, map[string]mockReply{
		front: {Status: 307, Location: "http://" + asset},
		asset: pngReply(t),
	}, &calls)
	item := store.ArtworkSubject{Kind: "album", Name: "Folded Maps", MBID: releaseID}
	result, err := p.Resolve(t.Context(), item)
	if err != nil || result.MBID != releaseID || result.MIME != "image/png" || !reflect.DeepEqual(calls, []string{front, asset}) {
		t.Fatalf("known release resolution: %+v, %v, %v", result, err, calls)
	}
}

func TestAlbumFallsBackToSmallerThumbnail(t *testing.T) {
	front := "coverartarchive.org/release/" + releaseID + "/front-"
	var calls []string
	p := mockProviders(t, map[string]mockReply{
		front + "500": {Status: 200, Body: make([]byte, MaxImage+1)},
		front + "250": pngReply(t),
	}, &calls)
	result, err := p.Resolve(t.Context(), store.ArtworkSubject{Kind: "album", MBID: releaseID})
	if err != nil || result.Image == nil || result.MBID != releaseID || !reflect.DeepEqual(calls, []string{front + "500", front + "250"}) {
		t.Fatalf("smaller thumbnail resolution: %+v, %v, %v", result, err, calls)
	}
}

func TestProviderThrottleSuppressesMoreRequests(t *testing.T) {
	p := NewProviders()
	p.gap = 0
	calls := 0
	p.http.Transport = providerTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"120"}},
			Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	for i := range 2 {
		_, err := p.fetch(t.Context(), musicBrainz+"artist", "application/json", 100)
		var throttle *ProviderWait
		if !errors.As(err, &throttle) || time.Until(throttle.Until) < 119*time.Second ||
			throttle.Host != "musicbrainz.org" || throttle.Reason != "HTTP 429" || throttle.alreadyPaused != (i == 1) {
			t.Fatalf("unexpected cooldown %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("a throttled provider got %d requests", calls)
	}
}

func TestMusicBrainzRetriesShortGlobalRateLimitsBeforeSwitchingToBackup(t *testing.T) {
	p := NewProvidersWithFallbacks("123", "fanart-key")
	p.gap = 0
	calls := 0
	p.http.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Hostname() != "musicbrainz.org" {
			t.Fatalf("unexpected backup request to %s", req.URL.Hostname())
		}
		headers := make(http.Header)
		headers.Set("X-RateLimit-Zone", "search")
		headers.Set("Retry-After", "1")
		return &http.Response{StatusCode: 503, Header: headers, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	for i, seconds := range []time.Duration{2, 4, 8, 16, 32, 60} {
		// Expire each wait without sleeping through the provider cooldowns.
		p.music.cooldown.Store(nil)
		start := time.Now()
		_, err := p.fetch(t.Context(), musicBrainz+"release", "application/json", 100)
		var wait *ProviderWait
		if !errors.As(err, &wait) || wait.Until.Before(start.Add(seconds*time.Second)) ||
			wait.Until.After(time.Now().Add(seconds*time.Second)) || wait.quickRetry != (seconds < 60) ||
			wait.Reason != "HTTP 503 (search)" {
			t.Fatalf("probe %d had an unexpected cooldown: %+v, %v", i+1, wait, err)
		}
		if wait.quickRetry {
			_, groups := p.artworkWaits()
			if groups[1].wait == nil || groups[2].wait == nil {
				t.Fatal("a short retry should not enable the backup providers")
			}
			_, err := p.backupArtwork(t.Context(), store.ArtworkJob{
				ArtworkSubject: store.ArtworkSubject{Kind: "artist", Name: "Glass Harbor"},
			})
			if err != nil {
				t.Fatalf("short retry unexpectedly tried backup artwork: %v", err)
			}
		}
	}
	if calls != 6 || p.music.penalty != 0 {
		t.Fatalf("unexpected request count or persistent pacing penalty: %d, %d", calls, p.music.penalty)
	}
	_, groups := p.artworkWaits()
	if groups[1].wait != nil || groups[2].wait != nil {
		t.Fatal("sustained failures should allow the configured backup provider")
	}
	p.music.observeMusicStatus(http.StatusOK, "")
	if p.music.busy != 0 {
		t.Fatal("a successful request should reset the consecutive busy response count")
	}
}

func TestMusicBrainzSlowsDownAfterRateLimiting(t *testing.T) {
	var gate requestGate
	gate.observeMusicStatus(http.StatusServiceUnavailable, "")
	gate.observeMusicStatus(http.StatusTooManyRequests, "")
	gate.observeMusicStatus(http.StatusServiceUnavailable, "")
	if gate.penalty != 2 {
		t.Fatalf("the rate-limit slowdown should be capped, got %d", gate.penalty)
	}
	for range 7 {
		gate.observeMusicStatus(http.StatusOK, "")
	}
	if gate.penalty != 2 {
		t.Fatal("resumed normal request spacing too quickly")
	}
	for range 9 {
		gate.observeMusicStatus(http.StatusNotFound, "")
	}
	if gate.penalty != 0 {
		t.Fatalf("healthy responses should restore normal spacing, got %d", gate.penalty)
	}
}

func TestCoverArtRedirectsShareTheProviderPace(t *testing.T) {
	p := NewProviders()
	p.gap = 10 * time.Millisecond
	var starts []time.Time
	p.http.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		starts = append(starts, time.Now())
		headers := make(http.Header)
		status := http.StatusOK
		if req.URL.Hostname() == "coverartarchive.org" {
			status = http.StatusTemporaryRedirect
			headers.Set("Location", "https://archive.org/cover.jpg")
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader("cover"))}, nil
	})
	for range 2 {
		if _, err := p.fetch(t.Context(), coverArt+"front-500", "image/jpeg", 100); err != nil {
			t.Fatal(err)
		}
	}
	if len(starts) != 4 {
		t.Fatalf("expected two lookups and two redirects, got %d requests", len(starts))
	}
	for i := 1; i < len(starts); i++ {
		// fetch records the start just before handing off to the transport.
		if elapsed := starts[i].Sub(starts[i-1]); elapsed < p.gap-time.Millisecond {
			t.Fatalf("request %d bypassed the shared provider pace after %s", i+1, elapsed)
		}
	}
}

func TestWikimediaMaxlagPausesTheWholeProvider(t *testing.T) {
	p := NewProviders()
	p.gap = 0
	calls := 0
	p.http.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Hostname() != "www.wikidata.org" || req.URL.Query().Get("maxlag") != "5" {
			t.Fatalf("unexpected Wikidata request: %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Retry-After": {"120"}},
			Body: io.NopCloser(strings.NewReader(`{"error":{"code":"maxlag"}}`))}, nil
	})
	_, err := p.wikidataImage(t.Context(), "Q123", artistID)
	var throttle *ProviderWait
	if !errors.As(err, &throttle) || time.Until(throttle.Until) < 119*time.Second {
		t.Fatalf("Wikidata maxlag was not treated as a provider cooldown: %v", err)
	}
	for _, request := range []string{commonsAPI, "https://upload.wikimedia.org/example.png"} {
		_, err := p.fetch(t.Context(), request, "application/json", 100)
		if !errors.As(err, &throttle) || time.Until(throttle.Until) < 119*time.Second {
			t.Fatalf("Wikimedia cooldown did not cover %s: %v", request, err)
		}
	}
	if calls != 1 {
		t.Fatalf("requests sent during Wikimedia cooldown: %d", calls)
	}
}

func TestArtistGenresOnlyUsesAnUnambiguousMatch(t *testing.T) {
	const search = "musicbrainz.org/ws/2/artist"
	lookup := search + "/" + artistID
	name := "Glass Harbor"
	var calls []string
	replies := map[string]mockReply{
		search: jsonReply(map[string]any{"count": 1, "artists": []map[string]string{{"id": artistID, "name": name}}}),
		lookup: jsonReply(map[string]any{"id": artistID, "name": name, "genres": []map[string]any{
			{"name": "dream pop", "count": 1}, {"name": "indie rock", "count": 4},
			{"name": "Dream Pop", "count": 2}, {"name": "metal", "count": 0},
		}}),
	}
	p := mockProviders(t, replies, &calls)
	got, err := p.ArtistGenres(t.Context(), name)
	if err != nil || !reflect.DeepEqual(got, []string{"indie rock", "dream pop"}) || !reflect.DeepEqual(calls, []string{search, lookup}) {
		t.Fatalf("got genres %v, calls %v, error %v", got, calls, err)
	}
	calls = nil
	replies[search] = jsonReply(map[string]any{"count": 2, "artists": []map[string]string{
		{"id": artistID, "name": name}, {"id": otherID, "name": name},
	}})
	p = mockProviders(t, replies, &calls)
	got, err = p.ArtistGenres(t.Context(), name)
	if err != nil || len(got) != 0 || !reflect.DeepEqual(calls, []string{search}) {
		t.Fatalf("ambiguous artist yielded genres %v, calls %v, error %v", got, calls, err)
	}
}

func TestAlbumSearchAndAmbiguity(t *testing.T) {
	credits := []map[string]any{{"name": "Glass Harbor", "artist": map[string]string{"id": artistID, "name": "Glass Harbor"}}}
	candidate := func(id string, types []string) map[string]any {
		return map[string]any{
			"id": id, "title": "Folded Maps", "status": "Official", "artist-credit": credits,
			"disambiguation": "streaming service release",
			"release-group":  map[string]any{"id": groupID, "primary-type": "Album", "secondary-types": types},
		}
	}
	artist := func(id string) map[string]string { return map[string]string{"id": id, "name": "Glass Harbor"} }
	const searchRelease, searchArtist = "musicbrainz.org/ws/2/release", "musicbrainz.org/ws/2/artist"
	front := "coverartarchive.org/release/" + releaseID + "/front-500"
	groupLookup := "musicbrainz.org/ws/2/release-group/" + groupID
	groupFront := "coverartarchive.org/release-group/" + groupID + "/front-500"
	group := map[string]any{
		"id": groupID, "title": "Folded Maps", "primary-type": "Album", "artist-credit": credits,
	}
	for _, tc := range []struct {
		name      string
		releases  []map[string]any
		artists   []map[string]string
		wantCalls []string
		wantID    string
	}{
		{"strong exact match and missing release front", []map[string]any{candidate(releaseID, nil)}, []map[string]string{artist(artistID)},
			[]string{searchRelease, searchArtist, front, groupLookup, groupFront}, groupID},
		{"alternate editions", []map[string]any{candidate(releaseID, nil), candidate(otherID, nil)}, []map[string]string{artist(artistID)},
			[]string{searchRelease, searchArtist, front, groupLookup, groupFront}, groupID},
		{"compilation", []map[string]any{candidate(releaseID, []string{"Compilation"})}, nil, []string{searchRelease}, ""},
		{"same-name artist", []map[string]any{candidate(releaseID, nil)}, []map[string]string{artist(artistID), artist(otherID)}, []string{searchRelease, searchArtist}, ""},
		{"missing release", nil, nil, []string{searchRelease}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			p := mockProviders(t, map[string]mockReply{
				searchRelease: jsonReply(map[string]any{"count": len(tc.releases), "releases": tc.releases}),
				searchArtist:  jsonReply(map[string]any{"count": len(tc.artists), "artists": tc.artists}),
				front:         {Status: 404},
				groupLookup:   jsonReply(group),
				groupFront:    pngReply(t),
			}, &calls)
			item := store.ArtworkSubject{Kind: "album", Name: "Folded Maps", Credits: []string{"Glass Harbor"}}
			result, err := p.Resolve(t.Context(), item)
			if err != nil || result.MBID != tc.wantID || (result.Image != nil) != (tc.wantID != "") || !reflect.DeepEqual(calls, tc.wantCalls) {
				t.Fatalf("album resolution: %+v, %v, calls %v", result, err, calls)
			}
		})
	}
}

func TestAlbumSearchMatchesJoinedArtistCredits(t *testing.T) {
	var calls []string
	searchRelease := "musicbrainz.org/ws/2/release"
	front := "coverartarchive.org/release/" + releaseID + "/front-500"
	credits := []map[string]any{
		{"name": "Glass Harbor", "joinphrase": " & ", "artist": map[string]string{"id": artistID, "name": "Glass Harbor"}},
		{"name": "North Circuit", "artist": map[string]string{"id": otherID, "name": "North Circuit"}},
	}
	p := mockProviders(t, map[string]mockReply{
		searchRelease: jsonReply(map[string]any{"count": 1, "releases": []map[string]any{{
			"id": releaseID, "title": "Folded Maps", "status": "Official", "artist-credit": credits,
			"release-group": map[string]any{"id": groupID, "primary-type": "Album"},
		}}}),
		front: pngReply(t),
	}, &calls)
	result, err := p.Resolve(t.Context(), store.ArtworkSubject{Kind: "album", Name: "Folded Maps", Credits: []string{"Glass Harbor & North Circuit"}})
	if err != nil || result.MBID != releaseID || len(result.Image) == 0 || !reflect.DeepEqual(calls, []string{searchRelease, front}) {
		t.Fatalf("joined album credits: %+v, %v, %v", result, err, calls)
	}
}

func TestArtistPhotoUsesReciprocalIdentityAndCredit(t *testing.T) {
	artist := "musicbrainz.org/ws/2/artist/" + artistID
	wikidata := "www.wikidata.org/w/api.php"
	commons := "commons.wikimedia.org/w/api.php"
	asset := "upload.wikimedia.org/example.jpg"
	for _, scenario := range []struct{ match, ambiguous bool }{{true, false}, {false, false}, {true, true}} {
		var calls []string
		expected := artistID
		if !scenario.match {
			expected = otherID
		}
		claim := func(value string) map[string]any {
			return map[string]any{"rank": "normal", "mainsnak": map[string]any{
				"snaktype": "value", "datavalue": map[string]string{"value": value},
			}}
		}
		photos := []map[string]any{claim("Artist photograph.jpg")}
		if scenario.ambiguous {
			photos = append(photos, claim("Another photograph.png"))
		}
		p := mockProviders(t, map[string]mockReply{
			artist: jsonReply(map[string]any{"id": artistID, "name": "Glass Harbor", "relations": []map[string]any{
				{"type": "wikidata", "url": map[string]string{"resource": "https://www.wikidata.org/wiki/Q123"}},
			}}),
			wikidata: jsonReply(map[string]any{"entities": map[string]any{"Q123": map[string]any{"claims": map[string]any{
				"P18": photos, "P434": []map[string]any{claim(expected)},
			}}}}),
			commons: {Status: 200, Body: []byte(`{"query":{"pages":[{"imageinfo":[{"thumburl":"https://upload.wikimedia.org/example.jpg","descriptionurl":"https://commons.wikimedia.org/wiki/File:Artist.jpg","extmetadata":{"Artist":{"value":"<a href=\"/wiki/User:Example\">Ada &amp; Co</a>"},"LicenseShortName":{"value":"CC BY-SA 4.0"}}}]}]}}`)},
			asset:   pngReply(t),
		}, &calls)
		result, err := p.Resolve(t.Context(), store.ArtworkSubject{Kind: "artist", Name: "Glass Harbor", MBID: artistID})
		if err != nil {
			t.Fatal(err)
		}
		if !scenario.match || scenario.ambiguous {
			if result.Image != nil || len(calls) != 2 {
				t.Fatalf("uncertain artist got a photo or probed Commons: %+v, %v", result, calls)
			}
			continue
		}
		if result.MBID != artistID || result.Credit != "Ada & Co" || result.License != "CC BY-SA 4.0" ||
			!strings.HasPrefix(result.SourceURL, "https://commons.wikimedia.org/") ||
			result.LicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" ||
			!reflect.DeepEqual(calls, []string{artist, wikidata, commons, asset}) {
			t.Fatalf("photo attribution and identity: %+v, %v", result, calls)
		}
	}
}

func TestArtistPhotoUsesLicensedCommonsImageRelationship(t *testing.T) {
	var calls []string
	artist := "musicbrainz.org/ws/2/artist/" + artistID
	commons := "commons.wikimedia.org/w/api.php"
	asset := "upload.wikimedia.org/example.jpg"
	p := mockProviders(t, map[string]mockReply{
		artist: jsonReply(map[string]any{"id": artistID, "name": "Glass Harbor", "relations": []map[string]any{
			{"type": "image", "url": map[string]string{"resource": "https://upload.wikimedia.org/wikipedia/commons/a/a0/Artist_photo.jpg"}},
		}}),
		commons: {Status: 200, Body: []byte(`{"query":{"pages":[{"imageinfo":[{"thumburl":"https://upload.wikimedia.org/example.jpg","descriptionurl":"https://commons.wikimedia.org/wiki/File:Artist_photo.jpg","extmetadata":{"Artist":{"value":"Ada"},"LicenseShortName":{"value":"CC BY 4.0"}}}]}]}}`)},
		asset:   pngReply(t),
	}, &calls)
	result, err := p.Resolve(t.Context(), store.ArtworkSubject{Kind: "artist", Name: "Glass Harbor", MBID: artistID})
	if err != nil || result.MBID != artistID || result.Credit != "Ada" || len(result.Image) == 0 ||
		result.LicenseURL != "https://creativecommons.org/licenses/by/4.0/" || !reflect.DeepEqual(calls, []string{artist, commons, asset}) {
		t.Fatalf("related artist photo: %+v, %v, %v", result, err, calls)
	}
}

type resolveFunc func(context.Context, store.ArtworkSubject) (store.ArtworkResult, error)

func (f resolveFunc) Resolve(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	return f(ctx, item)
}

func TestArtworkQueueContinuesAlbumsDuringWikimediaCooldown(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InitializeLocalHistory(ctx, store.LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	album := "Folded Maps"
	play := store.ListenInput{
		PlayedAtUnix: now.Unix() - 1, Title: "Paper Satellites", Album: &album,
		Artists: []string{"Glass Harbor"}, ReleaseMBID: releaseID,
	}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]store.ListenInput{{play}}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueueLibraryArtwork(ctx, 1, now.Unix()); err != nil {
		t.Fatal(err)
	}
	var calls []string
	front := "coverartarchive.org/release/" + releaseID + "/front-500"
	p := mockProviders(t, map[string]mockReply{front: pngReply(t)}, &calls)
	p.wikimedia.cooldown.Store(&ProviderWait{Host: "commons.wikimedia.org", Reason: "HTTP 429", Until: now.Add(time.Minute)})
	queue := NewQueue(db, p)
	if worked, err := queue.Step(ctx); !worked || err != nil || !reflect.DeepEqual(calls, []string{front}) {
		t.Fatalf("healthy album lookup was blocked: %t, %v, %v", worked, err, calls)
	}
	if progress, err := db.ArtworkProgress(ctx, 1); err != nil || progress != (store.ArtworkProgress{Total: 2, Ready: 1, Pending: 1}) {
		t.Fatalf("the artist should still be pending: %+v, %v", progress, err)
	}
	if due, hold, reason, err := queue.Schedule(ctx); err != nil || due == nil || *due < now.Add(time.Minute).Unix() ||
		hold != 0 || reason != "commons.wikimedia.org HTTP 429" {
		t.Fatalf("the remaining artist should wake after cooldown: %v, %d, %s, %v", due, hold, reason, err)
	}
}

func TestArtworkQueueContinuesKnownReleasesDuringMusicBrainzCooldown(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InitializeLocalHistory(ctx, store.LocalSettings{Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	fixtures := []struct{ album, id string }{
		{"Known album", releaseID},
		{"No front cover", otherID},
		{"Unidentified album", ""},
	}
	var plays []store.ListenInput
	for i, fixture := range fixtures {
		plays = append(plays, store.ListenInput{
			PlayedAtUnix: now.Unix() - int64(i) - 1, Title: fixture.album + " track", Album: &fixture.album,
			Artists: []string{"Glass Harbor"}, ReleaseMBID: fixture.id,
		})
	}
	if _, err := db.ImportLocalHistory(ctx, "lastfm", [][]store.ListenInput{plays}, now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueueLibraryArtwork(ctx, 1, now.Unix()); err != nil {
		t.Fatal(err)
	}
	var calls []string
	front := "coverartarchive.org/release/" + releaseID + "/front-500"
	noFront := "coverartarchive.org/release/" + otherID + "/front-500"
	const previousReleaseID = "0a000000-0000-4000-8000-000000000005"
	previousMatch := "coverartarchive.org/release/" + previousReleaseID + "/front-500"
	p := mockProviders(t, map[string]mockReply{front: pngReply(t), noFront: {Status: 404}, previousMatch: pngReply(t)}, &calls)
	wait := &ProviderWait{Host: "musicbrainz.org", Reason: "HTTP 503", Until: now.Add(time.Minute)}
	p.music.cooldown.Store(wait)
	queue := NewQueue(db, p)
	for range 2 {
		if worked, err := queue.Step(ctx); !worked || err != nil {
			t.Fatalf("the archive lookup should proceed without MusicBrainz: %t, %v", worked, err)
		}
	}
	if worked, err := queue.Step(ctx); worked || err != nil || len(calls) != 2 || !slices.Contains(calls, front) || !slices.Contains(calls, noFront) {
		t.Fatalf("cover lookup repeated or used MusicBrainz during its cooldown: %t, %v, %v", worked, err, calls)
	}
	if progress, err := db.ArtworkProgress(ctx, 1); err != nil || progress != (store.ArtworkProgress{Total: 4, Ready: 1, Pending: 3}) {
		t.Fatalf("missing front cover should wait for edition checks: %+v, %v", progress, err)
	}
	if due, hold, reason, err := queue.Schedule(ctx); err != nil || due == nil || *due != wait.Until.Unix()+1 ||
		hold != 0 || reason != "musicbrainz.org HTTP 503" {
		t.Fatalf("remaining items should wait until the provider is available: %v, %d, %s, %v", due, hold, reason, err)
	}
	matched, err := db.NextArtwork(ctx, now.Unix(), store.ArtworkUnidentifiedAlbums)
	if err != nil || matched == nil {
		t.Fatalf("the album without an ID should remain queued: %v, %v", matched, err)
	}
	at := now.Unix()
	if err := db.FinishArtwork(ctx, *matched, store.ArtworkResult{MBID: previousReleaseID}, "retrying", &at, 1); err != nil {
		t.Fatal(err)
	}
	if worked, err := queue.Step(ctx); !worked || err != nil || len(calls) != 3 || calls[2] != previousMatch {
		t.Fatalf("a verified prior match should also go directly to the archive: %t, %v, %v", worked, err, calls)
	}
}

func TestPersistentQueueDeduplicatesAndCachesMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "viewer.db")
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	day, _ := calendar.ParseDate("2026-02-13")
	w := store.Window{Kind: "initial", From: day, Until: day, Start: day.Unix(), End: day.AddDate(0, 0, 1).Unix()}
	if err := db.SaveSource(t.Context(), store.SourceIdentity{URL: "http://fixture", Timezone: "UTC"}, store.SourceSettings{}, w.Start); err != nil {
		t.Fatal(err)
	}
	album := "Folded Maps"
	first := store.ListenInput{PlayedAtUnix: w.Start + 1, Title: "Paper Satellites", Artists: []string{"Artist One"},
		Album: &album, AlbumArtists: []string{"Glass Harbor"}}
	second := store.ListenInput{PlayedAtUnix: w.Start + 2, Title: "Quiet Relay", Artists: []string{"Artist Two"},
		Album: &album, AlbumArtists: []string{"Glass Harbor"}}
	if err := db.SavePendingWindow(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	if err := db.CommitWindow(t.Context(), w, []store.ListenInput{first, second}, w.End); err != nil {
		t.Fatal(err)
	}
	ids := []string{first.Identity() + ".1", second.Identity() + ".1"}
	now := time.Now().Unix()
	batch, err := db.LookupArtwork(t.Context(), ids, nil, now, true)
	if err != nil || batch.Albums[ids[0]].Key == "" || batch.Albums[ids[0]].Key != batch.Albums[ids[1]].Key {
		t.Fatalf("two tracks queued twice for the same album: %+v %v", batch, err)
	}
	wait := &ProviderWait{Until: time.Now().Add(time.Minute), alreadyPaused: true}
	paused := &Queue{db: db, providers: resolveFunc(func(context.Context, store.ArtworkSubject) (store.ArtworkResult, error) {
		return store.ArtworkResult{}, wait
	})}
	if worked, err := paused.Step(t.Context()); worked || err != wait {
		t.Fatalf("a paused provider should defer the queue: %t, %v", worked, err)
	}
	if job, err := db.NextArtwork(t.Context(), now, store.ArtworkAll); err != nil || job == nil || job.Failures != 0 {
		t.Fatalf("the paused provider must leave the unattempted job queued: %+v, %v", job, err)
	}
	var processed []store.ArtworkSubject
	q := &Queue{db: db, providers: resolveFunc(func(_ context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
		processed = append(processed, item)
		return store.ArtworkResult{}, nil
	})}
	if worked, err := q.Step(t.Context()); err != nil || !worked {
		t.Fatalf("artwork was not picked up by the queue: %t, %v", worked, err)
	}
	if worked, err := q.Step(t.Context()); err != nil || worked || len(processed) != 1 {
		t.Fatalf("the same album ran more than once: %t, %v, %+v", worked, err, processed)
	}
	if !reflect.DeepEqual(processed[0].Credits, []string{"Glass Harbor"}) {
		t.Fatalf("sent track credits to provider: %+v", processed[0])
	}
	batch, err = db.LookupArtwork(t.Context(), ids, nil, now, true)
	if err != nil || batch.Albums[ids[0]].State != "missing" {
		t.Fatalf("missing result not committed: %+v, %v", batch, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer saved.Close()
	if job, err := saved.NextArtwork(t.Context(), now+3600, store.ArtworkAll); err != nil || job != nil {
		t.Fatalf("negative cache did not survive restart: %+v, %v", job, err)
	}
	if job, err := saved.NextArtwork(t.Context(), now+int64(missingRetry.Seconds())+5, store.ArtworkAll); err != nil || job == nil {
		t.Fatalf("missing result was not made eligible for retry: %+v, %v", job, err)
	}
	if state, delay, _ := artworkOutcome(store.ArtworkResult{}, &ProviderWait{Until: time.Now().Add(90 * time.Second)}, 0); state != "retrying" || delay < 89*time.Second {
		t.Fatalf("ignored Retry-After: %s, %v", state, delay)
	}
}
