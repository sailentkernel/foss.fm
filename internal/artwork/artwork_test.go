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
		var auth string
		if r.URL.Hostname() == "api.listenbrainz.org" {
			auth = "Token " + p.listenBrainzToken
		}
		if r.Method != "GET" || r.URL.Scheme != "https" || r.Header.Get("User-Agent") != userAgent ||
			r.Header.Get("Authorization") != auth || r.Header.Get("Referer") != "" {
			t.Errorf("unexpected provider request metadata for %s", route)
		}
		reply, ok := replies[route]
		if route == wikidataRoute && r.URL.Query().Get("action") == "wbsearchentities" {
			reply, ok = replies[route+"?search="+r.URL.Query().Get("search")]
			if !ok {
				reply, ok = jsonReply(map[string]any{"search": []any{}}), true
			}
		}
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
	for range 2 {
		_, err := p.fetch(t.Context(), musicBrainz+"artist", "application/json", 100)
		var throttle *ProviderWait
		if !errors.As(err, &throttle) || time.Until(throttle.Until) < 119*time.Second ||
			throttle.Host != "musicbrainz.org" || throttle.Reason != "HTTP 429" {
			t.Fatalf("unexpected cooldown %v", err)
		}
	}
	if calls != 1 {
		t.Fatalf("a throttled provider got %d requests", calls)
	}
}

func TestMusicBrainzBacksOffOnRepeatedSearchRateLimits(t *testing.T) {
	p := NewProviders()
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
			wait.Until.After(time.Now().Add(seconds*time.Second)) ||
			wait.Reason != "HTTP 503 (search)" {
			t.Fatalf("probe %d had an unexpected cooldown: %+v, %v", i+1, wait, err)
		}
	}
	if calls != 6 || p.music.penalty != 0 {
		t.Fatalf("unexpected request count or persistent pacing penalty: %d, %d", calls, p.music.penalty)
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

func TestWikidataMaxlagDoesNotBlockCommons(t *testing.T) {
	p := NewProviders()
	p.gap = 0
	var calls []string
	p.http.Transport = providerTransport(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Hostname())
		if req.URL.Hostname() == "www.wikidata.org" {
			if req.URL.Query().Get("maxlag") != "5" {
				t.Fatalf("unexpected Wikidata request: %s", req.URL)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Retry-After": {"120"}},
				Body: io.NopCloser(strings.NewReader(`{"error":{"code":"maxlag"}}`))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	for range 2 {
		_, err := p.wikidataClaims(t.Context(), "Q123")
		var throttle *ProviderWait
		if !errors.As(err, &throttle) || time.Until(throttle.Until) < 119*time.Second {
			t.Fatalf("Wikidata maxlag was not treated as a provider cooldown: %v", err)
		}
	}
	if _, err := p.fetch(t.Context(), commonsAPI, "application/json", 100); err != nil ||
		!slices.Equal(calls, []string{"www.wikidata.org", "commons.wikimedia.org"}) {
		t.Fatalf("Wikidata cooldown blocked another provider or repeated requests: %v, %v", calls, err)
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
			[]string{searchRelease, searchArtist, front, groupLookup, groupFront}, releaseID},
		{"alternate editions", []map[string]any{candidate(releaseID, nil), candidate(otherID, nil)}, []map[string]string{artist(artistID)},
			[]string{searchRelease, searchArtist, front, groupLookup, groupFront}, releaseID},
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
			if result.Image != nil || len(calls) != 3 {
				t.Fatalf("uncertain artist got a photo or probed Commons: %+v, %v", result, calls)
			}
			continue
		}
		if result.MBID != artistID || result.Credit != "Ada & Co" || result.License != "CC BY-SA 4.0" ||
			!strings.HasPrefix(result.SourceURL, "https://commons.wikimedia.org/") ||
			result.LicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" ||
			!reflect.DeepEqual(calls, []string{wikidata, artist, wikidata, commons, asset}) {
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
		result.LicenseURL != "https://creativecommons.org/licenses/by/4.0/" || !reflect.DeepEqual(calls, []string{wikidataRoute, artist, commons, asset}) {
		t.Fatalf("related artist photo: %+v, %v, %v", result, err, calls)
	}
}

type resolveFunc func(context.Context, store.ArtworkSubject) (store.ArtworkResult, error)

func (f resolveFunc) Resolve(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	return f(ctx, item)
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
	if job, err := saved.NextArtwork(t.Context(), now+3600); err != nil || job != nil {
		t.Fatalf("negative cache did not survive restart: %+v, %v", job, err)
	}
	if job, err := saved.NextArtwork(t.Context(), now+int64(missingRetry.Seconds())+5); err != nil || job == nil {
		t.Fatalf("missing result was not made eligible for retry: %+v, %v", job, err)
	}
	if state, delay, _ := artworkOutcome(store.ArtworkResult{}, &ProviderWait{Until: time.Now().Add(90 * time.Second)}, 0); state != "retrying" || delay < 89*time.Second {
		t.Fatalf("ignored Retry-After: %s, %v", state, delay)
	}
}

func TestRemovedHistoryDoesNotReachProviders(t *testing.T) {
	ctx, now := t.Context(), time.Now()
	album := "Folded Maps"
	play := store.ListenInput{Title: "Signal", Album: &album, Artists: []string{"Relay"}, PlayedAtUnix: now.Unix() - 1}
	db := artworkHistory(t, filepath.Join(t.TempDir(), "history.db"), now, play)
	page, err := db.ListListens(ctx, store.ListenQuery{Limit: 1})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("listen: %+v %v", page, err)
	}
	id := page.Items[0].ID
	inFlight, err := db.NextArtwork(ctx, now.Unix())
	if err != nil || inFlight == nil {
		t.Fatalf("claim: %+v %v", inFlight, err)
	}
	if err := db.DeleteListen(ctx, id, now); err != nil {
		t.Fatal(err)
	}
	retry := now.Add(time.Minute).Unix()
	if err := db.FinishArtwork(ctx, *inFlight, store.ArtworkResult{}, "retrying", &retry, 1, "offline"); err != nil {
		t.Fatal(err)
	}
	if due, err := db.ArtworkDue(ctx); err != nil || due != nil {
		t.Fatalf("removed artwork rescheduled: %v %v", due, err)
	}
	if status, err := db.ArtworkProgress(ctx, 1); err != nil || status.Total != 0 {
		t.Fatalf("stale progress: %+v %v", status, err)
	}

	// An older browser lookup or scan can enqueue after the deletion commits.
	// Simulate that using the original key, and exercise the real queue.
	if ok, err := db.OverrideArtwork(ctx, inFlight.Key, "auto", "", "", nil, now.Unix()); err != nil || !ok {
		t.Fatalf("stale job: %v %v", ok, err)
	}
	q := &Queue{db: db, providers: resolveFunc(func(_ context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
		t.Fatalf("provider called for removed subject: %s", item.Key)
		return store.ArtworkResult{}, nil
	})}
	if worked, err := q.Step(ctx); err != nil || worked {
		t.Fatalf("dispatch: %v %v", worked, err)
	}
	if due, err := db.ArtworkDue(ctx); err != nil || due != nil {
		t.Fatalf("stale job still scheduled: %v %v", due, err)
	}
}

func TestArtworkEditRetainsSharedIdentitiesAndPins(t *testing.T) {
	ctx, now := t.Context(), time.Now()
	first, second := "Window", "WINDOW"
	db := artworkHistory(t, filepath.Join(t.TempDir(), "history.db"), now,
		store.ListenInput{Title: "A", Album: &first, Artists: []string{"Glass Harbor"}, AlbumArtists: []string{"One", "Two"}, PlayedAtUnix: now.Unix() - 1},
		store.ListenInput{Title: "B", Album: &second, Artists: []string{"GLASS  HARBOR"}, AlbumArtists: []string{"two", "one"}, PlayedAtUnix: now.Unix() - 2})
	page, err := db.ListListens(ctx, store.ListenQuery{Limit: 2})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("listens: %+v %v", page, err)
	}
	id := page.Items[0].ID
	batch, err := db.LookupArtwork(ctx, []string{id}, nil, now.Unix(), true)
	if err != nil || batch.QueueError != nil {
		t.Fatalf("lookup: %v %v", err, batch.QueueError)
	}
	key := batch.Albums[id].Key
	if ok, err := db.OverrideArtwork(ctx, key, "auto", releaseID, "", nil, now.Unix()); err != nil || !ok {
		t.Fatalf("pin: %v %v", ok, err)
	}
	if err := db.DeleteListen(ctx, id, now); err != nil {
		t.Fatal(err)
	}
	if progress, err := db.ArtworkProgress(ctx, 1); err != nil || progress.Pending != 2 {
		t.Fatalf("shared jobs lost: %+v %v", progress, err)
	}
	job, err := db.NextArtwork(ctx, now.Unix())
	if err != nil || job == nil || job.Key != key || job.MBID != releaseID {
		t.Fatalf("shared pin: %+v %v", job, err)
	}
	edit := store.ListenInput{Title: "B", Artists: []string{"New Artist"}, PlayedAtUnix: now.Unix() - 2}
	if _, err := db.UpdateListen(ctx, page.Items[1].ID, edit, now); err != nil {
		t.Fatal(err)
	}
	if due, err := db.ArtworkDue(ctx); err != nil || due != nil {
		t.Fatalf("stale after edit: %v %v", due, err)
	}
	if _, err := db.UpdateListen(ctx, page.Items[1].ID, page.Items[1].ListenInput, now); err != nil {
		t.Fatal(err)
	}
	batch, err = db.LookupArtwork(ctx, []string{page.Items[1].ID}, nil, now.Unix(), true)
	if got := batch.Albums[page.Items[1].ID]; err != nil || got.PinnedMBID != releaseID || got.NextAttempt == nil {
		t.Fatalf("restored pin: %+v %v", got, err)
	}
}
