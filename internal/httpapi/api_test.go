package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/calendar"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

func parseDate(t *testing.T, text string) time.Time {
	t.Helper()
	date, err := calendar.ParseDate(text)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

func parseInstant(t *testing.T, text string) int64 {
	t.Helper()
	date, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	return date.Unix()
}

func testStore(t *testing.T, start int64) *store.Store {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SaveSource(t.Context(), store.SourceIdentity{URL: "http://fixture", Timezone: "Europe/Helsinki"}, store.SourceSettings{}, start); err != nil {
		t.Fatal(err)
	}
	return db
}

func seedDemo(t *testing.T, partial bool) *store.Store {
	t.Helper()
	start := parseInstant(t, "2026-02-07T22:00:00Z")
	if partial {
		start = parseInstant(t, "2026-02-11T10:00:00Z")
	}
	db := testStore(t, start)
	fixture, err := os.ReadFile("../../testdata/demo/listens.json")
	if err != nil {
		t.Fatal(err)
	}
	var items []listen
	if err := json.Unmarshal(fixture, &items); err != nil {
		t.Fatal(err)
	}
	var rows []store.ListenInput
	for _, item := range items {
		at := parseInstant(t, item.PlayedAt)
		if at >= start {
			rows = append(rows, store.ListenInput{
				PlayedAtUnix: at, Title: item.Title, Artists: item.Artists, Album: item.Album, DurationSeconds: item.DurationSeconds,
			})
		}
	}
	w := store.Window{
		Kind: "initial", From: parseDate(t, "2026-02-08"), Until: parseDate(t, "2026-02-13"),
		Start: start, End: parseInstant(t, "2026-02-13T22:00:00Z"),
	}
	commit(t, db, w, rows)
	return db
}

func commit(t *testing.T, db *store.Store, w store.Window, rows []store.ListenInput) {
	t.Helper()
	if err := db.SavePendingWindow(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	if err := db.CommitWindow(t.Context(), w, rows, w.End); err != nil {
		t.Fatal(err)
	}
}

func readHandler(db *store.Store) http.Handler {
	return api{db: db, now: time.Now}.handler(nil)
}

func request(h http.Handler, method, path string) *httptest.ResponseRecorder {
	result := httptest.NewRecorder()
	h.ServeHTTP(result, httptest.NewRequest(method, path, nil))
	return result
}

func get[T any](t *testing.T, h http.Handler, path string) T {
	t.Helper()
	res := request(h, "GET", "/api/v1"+path)
	if res.Code != 200 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s returned %d %s", path, res.Code, res.Body)
	}
	var body T
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestDemoStatisticsAndHistory(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	const dates = "?start_date=2026-02-11&end_date=2026-02-14&timezone=Europe/Helsinki"
	recent := get[listenPage](t, h, "/listens/recent?limit=2")
	if len(recent.Items) != 2 || recent.Items[0].Title != "Magnet Kites" ||
		recent.Items[1].ID != "0760da7716659d43e9ba4e431d1451034b0053f737d0af613a119c7e655e100c.1" ||
		recent.NextCursor == nil {
		t.Fatalf("unexpected recent page %#v", recent)
	}
	if page := get[listenPage](t, h, "/listens/recent?limit=100&cursor="+*recent.NextCursor); len(page.Items) != 3 || page.NextCursor != nil {
		t.Fatalf("unexpected second page %#v", page)
	}
	history := get[historyPage](t, h, "/listens"+dates+"&q=%20HaRbOr%20&limit=1")
	if len(history.Items) != 1 || history.Items[0].ID != recent.Items[1].ID ||
		history.Range == nil || history.Range.StartAt != "2026-02-10T22:00:00Z" ||
		history.NextCursor == nil || *history.NextCursor != *recent.NextCursor {
		t.Fatalf("unexpected first history page %#v", history)
	}
	history = get[historyPage](t, h, "/listens"+dates+"&q=harbor&cursor="+*history.NextCursor)
	if len(history.Items) != 3 || history.Items[0].PlayedAt != "2026-02-11T22:00:00Z" ||
		history.Items[1].Title != "Quiet Relay" || history.Items[2].PlayedAt != "2026-02-10T22:00:00Z" {
		t.Fatalf("unexpected remaining history %#v", history)
	}
	for _, q := range []string{"%25", "_", "hárbor"} {
		page := get[historyPage](t, h, "/listens?q="+q)
		if len(page.Items) != 0 || page.Items == nil || page.Range != nil {
			t.Fatalf("unexpected wildcard or accent matches %#v", page)
		}
	}
	want := totals{Plays: 5, UniqueTracks: 3, UniqueArtists: 2, KnownDurationSeconds: 360, PlaysWithDuration: 3, PlaysWithoutDuration: 2}
	if got := get[overview](t, h, "/stats/overview"+dates); got.Totals != want {
		t.Fatalf("unexpected overview %#v", got)
	}
	rank := get[rankings](t, h, "/stats/rankings"+dates)
	if !reflect.DeepEqual(rank.Artists, []rankedArtist{{"Glass Harbor", 4}, {"North Circuit", 4}}) ||
		!reflect.DeepEqual(rank.Tracks, []rankedTrack{
			{"Paper Satellites", []string{"Glass Harbor", "North Circuit"}, 3},
			{"Magnet Kites", []string{"North Circuit"}, 1}, {"Quiet Relay", []string{"Glass Harbor"}, 1},
		}) {
		t.Fatalf("unexpected rankings %#v", rank)
	}
	daily := get[activity](t, h, "/stats/activity"+dates)
	if len(daily.Days) != 3 {
		t.Fatalf("unexpected activity %#v", daily)
	}
	for i, plays := range []int64{2, 1, 2} {
		if day := daily.Days[i]; day.Plays == nil || *day.Plays != plays || day.ScanStatus != "scanned" {
			t.Fatalf("unexpected day %#v", day)
		}
	}
	cmp := get[comparison](t, h, "/stats/comparison"+dates)
	if cmp.Current.Totals != want || cmp.Previous.Totals != (totals{}) ||
		cmp.Previous.Range.StartDate != "2026-02-08" || cmp.PlayDelta == nil || *cmp.PlayDelta != 5 || cmp.PlayDeltaPct != nil {
		t.Fatalf("unexpected comparison %#v", cmp)
	}
}

func TestPartialAndSkippedDays(t *testing.T) {
	h := readHandler(seedDemo(t, true))
	const dates = "?start_date=2026-02-11&end_date=2026-02-15&timezone=Europe/Helsinki"
	daily := get[activity](t, h, "/stats/activity"+dates)
	if len(daily.Days) != 4 || daily.Days[0].ScanStatus != "partial" ||
		daily.Days[0].Plays == nil || *daily.Days[0].Plays != 1 ||
		daily.Days[3].ScanStatus != "unscanned" || daily.Days[3].Plays != nil {
		t.Fatalf("unexpected activity %#v", daily)
	}
	cmp := get[comparison](t, h, "/stats/comparison"+dates)
	if cmp.Current.Totals.Plays != 4 || cmp.PlayDelta != nil || cmp.PlayDeltaPct != nil {
		t.Fatalf("unexpected partial comparison %#v", cmp)
	}
	collapse := parseInstant(t, "2011-12-30T10:00:00Z")
	db := testStore(t, collapse-86400)
	commit(t, db, store.Window{Kind: "initial", From: parseDate(t, "2011-12-29"), Until: parseDate(t, "2011-12-29"),
		Start: collapse - 86400, End: collapse}, nil)
	daily = get[activity](t, readHandler(db), "/stats/activity?start_date=2011-12-30&end_date=2011-12-31&timezone=Pacific/Apia")
	if len(daily.Days) != 1 || daily.Range.StartAt != daily.Range.EndAt ||
		daily.Days[0].ScanStatus != "scanned" || daily.Days[0].Plays == nil || *daily.Days[0].Plays != 0 {
		t.Fatalf("unexpected skipped day %#v", daily)
	}
}

func TestQueryAndReadErrors(t *testing.T) {
	db := testStore(t, 0)
	h := readHandler(db)
	empty := get[listenPage](t, h, "/listens/recent")
	if empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != nil || empty.Coverage != (coverage{}) {
		t.Fatalf("unexpected fresh store %#v", empty)
	}
	status := get[historyStatus](t, h, "/history/status")
	if status.Coverage != (coverage{}) || status.LastWriteAt != nil {
		t.Fatalf("unexpected fresh status %#v", status)
	}
	badCursor := func(epoch string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(`[` + epoch + `,"` + strings.Repeat("a", 64) + `.1"]`))
	}
	for _, path := range []string{
		"/health?q=", "/history/status?x=1", "/listens/recent?limit=0", "/listens/recent?limit=101",
		"/listens/recent?limit=1&limit=1", "/listens/recent?cursor=", "/listens/recent?cursor=%zz",
		"/listens/recent?cursor=" + badCursor("null"), "/listens/recent?cursor=" + badCursor("1.3"),
		"/listens/recent?cursor=" + badCursor("253402300800"), "/listens?timezone=Local",
		"/listens?timezone=%2B24:00", "/listens?start_date=2026-01-01", "/listens?q=" + strings.Repeat("é", 101),
		"/stats/overview?start_date=2026-02-30&end_date=2026-03-02",
		"/stats/activity?start_date=2024-01-01&end_date=2025-01-02",
		"/stats/comparison?start_date=0001-01-01&end_date=0001-01-02",
		"/stats/overview?start_date=0001-01-01&end_date=0001-01-02&timezone=Europe/Helsinki",
		"/stats/rankings?limit=51",
	} {
		res := request(h, "GET", "/api/v1"+path)
		if res.Code != 400 || !strings.Contains(res.Body.String(), `"code":"invalid_query"`) {
			t.Errorf("%s returned %d %s", path, res.Code, res.Body)
		}
	}
	res := request(h, "POST", "/api/v1/health")
	if res.Code != 405 || res.Header().Get("Allow") != "GET" || !strings.Contains(res.Body.String(), "method_not_allowed") {
		t.Fatalf("unexpected method rejection %d %s", res.Code, res.Body)
	}
	res = request(h, "GET", "/api/v1/absent")
	if res.Code != 404 || !strings.Contains(res.Body.String(), "not_found") {
		t.Fatalf("unexpected missing route %d %s", res.Code, res.Body)
	}
	db.Close()
	res = request(h, "GET", "/api/v1/health")
	if res.Code != 503 || !strings.Contains(res.Body.String(), "store_unavailable") {
		t.Fatalf("unexpected store failure %d %s", res.Code, res.Body)
	}
}

func TestRankingTieOrderAndUnicodeSearch(t *testing.T) {
	day := parseDate(t, "2026-02-11")
	db := testStore(t, day.Unix())
	w := store.Window{Kind: "initial", From: day, Until: day, Start: day.Unix(), End: day.AddDate(0, 0, 1).Unix()}
	commit(t, db, w, []store.ListenInput{
		{PlayedAtUnix: w.Start, Title: "Ångström %_\x00Mix", Artists: []string{"A", "Z"}},
		{PlayedAtUnix: w.Start, Title: "Ångström %_\x00Mix", Artists: []string{"A"}},
		{PlayedAtUnix: w.Start, Title: "Ångström %_\x00Mix", Artists: []string{"A\""}},
	})
	h := readHandler(db)
	const dates = "?start_date=2026-02-11&end_date=2026-02-12"
	rank := get[rankings](t, h, "/stats/rankings"+dates)
	var credits [][]string
	for _, track := range rank.Tracks {
		credits = append(credits, track.Artists)
	}
	if !reflect.DeepEqual(credits, [][]string{{"A"}, {"A", "Z"}, {"A\""}}) {
		t.Fatalf("tracks sorted in the wrong artist list order: %v", credits)
	}
	for _, term := range []string{"%C3%A5NGSTR%C3%96M", "%25_%00mix"} {
		page := get[historyPage](t, h, "/listens?q="+term)
		if len(page.Items) != 3 {
			t.Fatalf("expected literal lowercase substring %s to match all three listens", term)
		}
	}
}

func TestAlbumRankingsUseReleaseIdentityCreditsAndSelectedDates(t *testing.T) {
	day := parseDate(t, "2026-02-11")
	db := testStore(t, day.Unix())
	w := store.Window{Kind: "initial", From: day, Until: day.AddDate(0, 0, 1), Start: day.Unix(), End: day.AddDate(0, 0, 2).Unix()}
	title, renamed, outside := "Shared title", "Source spelling changed", "Outside selected dates"
	release := "11111111-1111-4111-8111-111111111111"
	rows := []store.ListenInput{
		{PlayedAtUnix: w.Start, Title: "One", Artists: []string{"Guest A"}, Album: &title, AlbumArtists: []string{"Album artist"}, ReleaseMBID: release},
		{PlayedAtUnix: w.Start + 1, Title: "Two", Artists: []string{"Guest B"}, Album: &renamed, AlbumArtists: []string{"Album artist"}, ReleaseMBID: release},
		{PlayedAtUnix: w.Start + 2, Title: "Three", Artists: []string{"Guest C"}, Album: &title, AlbumArtists: []string{"Album artist"}, ReleaseMBID: release},
		{PlayedAtUnix: w.Start + 3, Title: "Legacy album credits", Artists: []string{"Solo"}, Album: &title},
		{PlayedAtUnix: w.Start + 4, Title: "Explicit album credits", Artists: []string{"Guest"}, Album: &title, AlbumArtists: []string{"Solo"}},
		{PlayedAtUnix: w.Start + 5, Title: "Same title, different artist", Artists: []string{"Other"}, Album: &title, AlbumArtists: []string{"Other"}},
		{PlayedAtUnix: w.Start + 6, Title: "No album metadata", Artists: []string{"Solo"}},
	}
	for i := range 8 {
		rows = append(rows, store.ListenInput{PlayedAtUnix: day.AddDate(0, 0, 1).Unix() + int64(i), Title: "Later play", Artists: []string{"Later"}, Album: &outside})
	}
	commit(t, db, w, rows)
	h := readHandler(db)
	const selected = "?start_date=2026-02-11&end_date=2026-02-12&timezone=UTC"
	ranked := get[rankings](t, h, "/stats/rankings"+selected).Albums
	if len(ranked) != 3 || ranked[0].Plays != 3 || ranked[0].ReleaseMBID != release ||
		ranked[1].Plays != 2 || !reflect.DeepEqual(ranked[1].Artists, []string{"Solo"}) || ranked[2].Plays != 1 {
		t.Fatalf("unexpected album rankings: %#v", ranked)
	}
	ids := make(map[string]bool)
	for _, listen := range get[historyPage](t, h, "/listens"+selected).Items {
		ids[listen.ID] = true
	}
	for _, album := range ranked {
		if !ids[album.ListenID] || album.Title == outside {
			t.Fatalf("album representative is outside selected history: %#v", album)
		}
	}
	if limited := get[rankings](t, h, "/stats/rankings"+selected+"&limit=1").Albums; len(limited) != 1 || limited[0].Plays != 3 {
		t.Fatalf("album ranking limit not applied: %#v", limited)
	}
	if all := get[rankings](t, h, "/stats/rankings?start_date=2026-02-11&end_date=2026-02-13&timezone=UTC").Albums; all[0].Title != outside || all[0].Plays != 8 {
		t.Fatalf("full range should include later album plays: %#v", all)
	}
}

func TestComparisonRoundingAndDefaultRange(t *testing.T) {
	start := parseDate(t, "2026-02-10")
	end := start.AddDate(0, 0, 2)
	db := testStore(t, start.Unix())
	w := store.Window{Kind: "initial", From: start, Until: end.AddDate(0, 0, -1), Start: start.Unix(), End: end.Unix()}
	// A one-play decline from 32 plays is exactly -3.125 percent.
	var rows []store.ListenInput
	for _, sample := range []struct{ end, count int }{{0, 32}, {1, 31}} {
		for n := 0; n < sample.count; n++ {
			rows = append(rows, store.ListenInput{PlayedAtUnix: start.AddDate(0, 0, sample.end).Unix() + int64(n), Title: "Quiet Relay", Artists: []string{"Glass Harbor"}})
		}
	}
	commit(t, db, w, rows)
	const dates = "?start_date=2026-02-11&end_date=2026-02-12"
	cmp := get[comparison](t, readHandler(db), "/stats/comparison"+dates)
	if cmp.PlayDelta == nil || *cmp.PlayDelta != -1 || cmp.PlayDeltaPct == nil || *cmp.PlayDeltaPct != -3.13 {
		t.Fatalf("unexpected rounded comparison %#v", cmp)
	}
	now, err := time.Parse(time.RFC3339, "2026-04-09T22:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := selectDates(map[string][]string{"timezone": {"Europe/Helsinki"}}, true, true, now)
	if err != nil || selected.days() != 30 || selected.wire().EndDate != "2026-04-10" ||
		selected.wire().StartAt != "2026-03-10T22:00:00Z" || selected.wire().EndAt != "2026-04-09T21:00:00Z" {
		t.Fatalf("unexpected default stats range %#v %v", selected, err)
	}
}

func TestActivityWhenClocksRollBackAcrossMidnight(t *testing.T) {
	// In St. John's the clock returned to November 6 at 02:31 UTC.
	// Coverage starts at the first November 7 midnight, before the rollback.
	start := parseInstant(t, "2010-11-07T02:30:00Z")
	end := parseInstant(t, "2010-11-08T03:30:00Z")
	db := testStore(t, start)
	commit(t, db, store.Window{Kind: "initial", From: parseDate(t, "2010-11-07"), Until: parseDate(t, "2010-11-08"),
		Start: start, End: end}, []store.ListenInput{
		{PlayedAtUnix: start, Title: "First Midnight", Artists: []string{"Glass Harbor"}},
		{PlayedAtUnix: parseInstant(t, "2010-11-07T02:45:00Z"), Title: "Late Evening", Artists: []string{"Glass Harbor"}},
		{PlayedAtUnix: parseInstant(t, "2010-11-07T03:30:00Z"), Title: "Second Midnight", Artists: []string{"Glass Harbor"}},
	})
	h := readHandler(db)
	for _, tc := range []struct {
		start, end, status string
		plays              int64
	}{
		{"2010-11-06", "2010-11-07", "partial", 1},
		{"2010-11-07", "2010-11-08", "scanned", 2},
	} {
		dates := "?timezone=America/St_Johns&start_date=" + tc.start + "&end_date=" + tc.end
		got := get[activity](t, h, "/stats/activity"+dates+"&detail=artists")
		if len(got.Days) != 1 || got.Days[0].Plays == nil || *got.Days[0].Plays != tc.plays || got.Days[0].ScanStatus != tc.status {
			t.Fatalf("unexpected activity for %s %#v", tc.start, got)
		}
		if !reflect.DeepEqual(got.Days[0].Artists, []string{"Glass Harbor"}) ||
			!reflect.DeepEqual(got.Days[0].Segments, []int64{tc.plays, 0}) {
			t.Fatalf("incorrect segments for %s: %+v", tc.start, got.Days[0])
		}
		day := get[struct {
			store.Breakdown
			Recent []listen
		}](t, h, "/stats/breakdown"+dates+"&mode=day")
		if day.Plays != tc.plays || len(day.Recent) != int(tc.plays) || len(day.Artists) != 1 || len(day.Artists[0].Songs) != int(tc.plays) {
			t.Fatalf("incorrect daily breakdown for %s: %+v", tc.start, day)
		}
		velocity := get[store.Velocity](t, h, "/stats/velocity"+dates)
		if len(velocity.Series) != 1 || !reflect.DeepEqual(velocity.Series[0].Values, []int64{tc.plays}) {
			t.Fatalf("incorrect velocity for %s: %+v", tc.start, velocity)
		}
	}
}

func TestCompactListeningViews(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	const dates = "?start_date=2026-02-11&end_date=2026-02-14&timezone=Europe%2FHelsinki"
	graph := get[store.ArtistMap](t, h, "/stats/artist-map"+dates)
	if len(graph.Nodes) != 2 || graph.Nodes[0].Plays != 4 || len(graph.Edges) != 1 || graph.Edges[0].Plays != 3 {
		t.Fatalf("incorrect artist map: %+v", graph)
	}
	tracks := get[store.ArtistTracks](t, h, "/library/artist-tracks"+dates+"&artist=Glass+Harbor&limit=1")
	if len(tracks.Items) != 1 || tracks.NextOffset == nil || *tracks.NextOffset != 1 {
		t.Fatalf("unexpected track page: %+v", tracks)
	}
	calendar := get[activity](t, h, "/stats/activity"+dates+"&detail=album")
	if calendar.Days[0].Album == nil || calendar.Days[0].Album.Title != "Folded Maps" {
		t.Fatalf("calendar is missing the daily top album: %+v", calendar.Days[0])
	}
	exclude := "&exclude=" + url.QueryEscape(`["Glass Harbor"]`)
	other := get[store.Breakdown](t, h, "/stats/breakdown"+dates+exclude)
	feed := get[listenPage](t, h, "/listens"+dates+exclude)
	if other.Plays != 1 || len(feed.Items) != 1 || len(other.Artists) != 1 || other.Artists[0].Name != "North Circuit" {
		t.Fatalf("collaborations leaked into the excluded play breakdown: %+v, %+v", other, feed)
	}
}

func TestDurationTotalsSaturate(t *testing.T) {
	start := parseDate(t, "2026-02-10")
	end := start.AddDate(0, 0, 2)
	db := testStore(t, start.Unix())
	maximum, one := int64(math.MaxInt64), int64(1)
	current := start.AddDate(0, 0, 1).Unix()
	commit(t, db, store.Window{Kind: "initial", From: start, Until: start.AddDate(0, 0, 1),
		Start: start.Unix(), End: end.Unix()}, []store.ListenInput{
		{PlayedAtUnix: current, Title: "Quiet Relay", Artists: []string{"Glass Harbor"}, DurationSeconds: &maximum},
		{PlayedAtUnix: current + 1, Title: "Quiet Relay", Artists: []string{"Glass Harbor"}, DurationSeconds: &one},
	})
	h := readHandler(db)
	const dates = "?start_date=2026-02-11&end_date=2026-02-12"
	overview := get[overview](t, h, "/stats/overview"+dates)
	if overview.Totals.KnownDurationSeconds != maximum || overview.Totals.PlaysWithDuration != 2 {
		t.Fatalf("unexpected overview %#v", overview)
	}
	cmp := get[comparison](t, h, "/stats/comparison"+dates)
	if cmp.Current.Totals != overview.Totals || cmp.Previous.Totals != (totals{}) {
		t.Fatalf("unexpected comparison %#v", cmp)
	}
}

func TestLifetimeAggregatesRecordedAndEstimatedTime(t *testing.T) {
	from, until := parseDate(t, "2022-01-01"), parseDate(t, "2026-02-13")
	db := testStore(t, from.Unix())
	length, recorded := int64(210), int64(120)
	rows := []store.ListenInput{
		{PlayedAtUnix: from.Unix(), Title: "Early Signal", Artists: []string{"Glass Harbor"}, TrackLengthSeconds: &length},
		{PlayedAtUnix: until.Unix(), Title: "Paper Satellites", Artists: []string{"Glass Harbor"}, DurationSeconds: &recorded, TrackLengthSeconds: &length},
		{PlayedAtUnix: until.Unix() + 1, Title: "Unmeasured", Artists: []string{"North Circuit"}},
	}
	commit(t, db, store.Window{Kind: "initial", From: from, Until: until, Start: from.Unix(), End: until.Unix() + 10}, rows)
	h := readHandler(db)
	dates := "?start_date=2022-01-01&end_date=2026-02-14&timezone=UTC"
	got := get[overview](t, h, "/stats/overview"+dates).Totals
	if got.Plays != 3 || got.KnownDurationSeconds != 120 || got.EstimatedDurationSeconds != 210 ||
		got.PlaysWithDuration != 1 || got.PlaysWithEstimatedDuration != 1 || got.PlaysWithoutDuration != 2 {
		t.Fatalf("unexpected lifetime totals: %+v", got)
	}
	page := get[historyPage](t, h, "/listens"+dates+"&q=early")
	if len(page.Items) != 1 || page.Items[0].TrackLengthSeconds == nil || *page.Items[0].TrackLengthSeconds != length ||
		page.Items[0].ID != rows[0].Identity()+".1" || page.Items[0].DurationSeconds != nil {
		t.Fatalf("unexpected updated listen: %+v", page.Items)
	}
}

func TestLibrarySearchAndExactHistory(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	artists := get[store.LibraryPage](t, h, "/library/search?kind=artists&q=hArBoR")
	if len(artists.Items) != 1 || artists.Items[0].Name != "Glass Harbor" || artists.Items[0].Plays != 4 {
		t.Fatalf("incorrect artist results: %+v", artists)
	}
	albums := get[store.LibraryPage](t, h, "/library/search?kind=albums&q=folded")
	if len(albums.Items) != 1 || albums.Items[0].Name != "Folded Maps" || albums.Items[0].Plays != 2 {
		t.Fatalf("incorrect album results: %+v", albums)
	}
	first := get[store.LibraryPage](t, h, "/library/search?kind=tracks&q=a&sort=name&limit=1")
	if len(first.Items) != 1 || first.Items[0].Name != "Magnet Kites" || first.NextOffset == nil || *first.NextOffset != 1 {
		t.Fatalf("incorrect first song page: %+v", first)
	}
	second := get[store.LibraryPage](t, h, "/library/search?kind=tracks&q=a&sort=name&limit=1&offset=1")
	if len(second.Items) != 1 || second.Items[0].Name != "Paper Satellites" || second.Items[0].Plays != 3 {
		t.Fatalf("incorrect second song page: %+v", second)
	}
	track := url.QueryEscape(`["Paper Satellites",["Glass Harbor","North Circuit"]]`)
	if hits := get[listenPage](t, h, "/listens?track="+track); len(hits.Items) != 3 {
		t.Fatalf("track route failed to preserve canonical credits: %+v", hits)
	}
	album := url.QueryEscape(`["Folded Maps",["Glass Harbor","North Circuit"]]`)
	if hits := get[listenPage](t, h, "/listens?album="+album); len(hits.Items) != 2 {
		t.Fatalf("album route included another release: %+v", hits)
	}
}

func TestArtistVelocityUsesLocalDatesAndFullCollaborationCredits(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	const period = "?start_date=2026-02-11&end_date=2026-02-14&timezone=Europe/Helsinki"
	response := get[store.Velocity](t, h, "/stats/velocity"+period)
	if !reflect.DeepEqual(response.Artists, []string{"Glass Harbor", "North Circuit"}) ||
		!reflect.DeepEqual(response.Series, []store.VelocitySeries{
			{Artist: "Glass Harbor", Values: []int64{2, 3, 4}},
			{Artist: "North Circuit", Values: []int64{1, 2, 4}},
		}) {
		t.Fatalf("incorrect cumulative chart: %+v", response)
	}
	artists := url.QueryEscape(`["North Circuit","Glass Harbor","North Circuit"]`)
	selection := get[store.Velocity](t, h, "/stats/velocity"+period+"&artists="+artists)
	if len(selection.Artists) != 0 || len(selection.Series) != 2 || !reflect.DeepEqual(selection.Series[0], response.Series[1]) {
		t.Fatalf("incorrect selected series: %+v", selection)
	}
}

func TestMusicProfileKeepsLifetimeAlbumsAndPeriodCounts(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	query := url.Values{
		"artist": {"Glass Harbor"}, "start_date": {"2026-02-12"}, "end_date": {"2026-02-13"}, "timezone": {"Europe/Helsinki"},
	}
	profile := get[musicProfile](t, h, "/library/profile?"+query.Encode())
	if profile.FirstPlayed == nil || *profile.FirstPlayed != "2026-02-10T22:00:00Z" ||
		profile.Plays != 1 || profile.Seconds != 150 || profile.Known != 1 || profile.Estimated != 0 ||
		len(profile.Recent) != 1 || len(profile.Tracks) != 1 || profile.Tracks[0].Plays != 1 ||
		profile.AlbumCount != 2 || len(profile.Albums) != 2 ||
		profile.Albums[0].Title != "Night Index" || profile.Albums[0].Plays != 0 ||
		profile.Albums[1].Title != "Folded Maps" || profile.Albums[1].Plays != 1 {
		t.Fatalf("unexpected music profile: %+v", profile)
	}
	query.Del("artist")
	query.Set("album", profile.Albums[1].Key)
	album := get[musicProfile](t, h, "/library/profile?"+query.Encode())
	if album.Latest == nil || album.Latest.ID != profile.Albums[1].ListenID || album.Plays != 1 || len(album.Tracks) != 1 {
		t.Fatalf("unexpected album profile: %+v", album)
	}
}

func TestImportedAlbumWithoutAlbumCreditsCanQueueArtwork(t *testing.T) {
	db := seedDemo(t, false)
	page, err := db.ListListens(t.Context(), store.ListenQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range page.Items {
		if row.Album == nil || len(row.AlbumArtists) != 0 {
			continue
		}
		batch, err := db.LookupArtwork(t.Context(), []string{row.ID}, nil, time.Now().Unix(), true)
		if err != nil || batch.Albums[row.ID].State != "pending" {
			t.Fatalf("album from older history did not queue: %+v, %v", batch, err)
		}
		return
	}
	t.Fatal("fixture is missing a legacy album")
}

func TestListenCollectionSharesArtworkReferences(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	const dates = "?start_date=2026-02-11&end_date=2026-02-14&timezone=Europe/Helsinki"
	individual := get[collectionPage](t, h, "/listens/collection"+dates)
	references := get[collectionPage](t, h, "/listens/collection"+dates+"&mode=references")
	if len(individual.Plays) != 5 || len(references.Plays) != 5 || len(references.Tracks) != 4 ||
		references.NextCursor != nil {
		t.Fatalf("unexpected collection: %+v", references)
	}
	firstByTrack := map[int]any{}
	for i, play := range references.Plays {
		track := int(play[2].(float64))
		if _, ok := firstByTrack[track]; !ok {
			firstByTrack[track] = individual.Plays[i][0]
		}
		if play[0] != nil || references.Tracks[track][5] != firstByTrack[track] ||
			!reflect.DeepEqual(play[1:], individual.Plays[i][1:]) {
			t.Fatalf("incorrect reference for play %v and metadata %v", play, references.Tracks[track])
		}
	}
}

func TestBrowseCatalogRanksArtistsAndAlbumsWithinTheSelectedDates(t *testing.T) {
	h := readHandler(seedDemo(t, false))
	const dates = "?start_date=2026-02-11&end_date=2026-02-14&timezone=Europe/Helsinki"
	type albumPage struct {
		Items []profileAlbum `json:"items"`
		Next  *int           `json:"next_offset"`
	}
	albums := get[albumPage](t, h, "/library/albums"+dates+"&limit=1")
	if len(albums.Items) != 1 || albums.Items[0].Title != "Folded Maps" || albums.Items[0].Plays != 2 || albums.Next == nil || *albums.Next != 1 {
		t.Fatalf("unexpected first album page %+v", albums)
	}
	second := get[albumPage](t, h, "/library/albums"+dates+"&limit=1&offset=1")
	if len(second.Items) != 1 || second.Items[0].Title != "Night Index" || second.Next != nil {
		t.Fatalf("unexpected second album page %+v", second)
	}
	recent := get[albumPage](t, h, "/library/albums"+dates+"&sort=recent&limit=1")
	if len(recent.Items) != 1 || recent.Items[0].ListenID != second.Items[0].ListenID {
		t.Fatalf("recent albums did not sort by latest listen %+v", recent)
	}

	type artistPage struct {
		Items      []catalogArtist `json:"items"`
		Count      int             `json:"count"`
		TotalCount int             `json:"total_count"`
		Total      int             `json:"total"`
	}
	catalog := get[artistPage](t, h, "/library/artists"+dates+"&sort=seconds&covers=true&limit=1")
	if len(catalog.Items) != 1 || catalog.Count != 2 || catalog.TotalCount != 2 || catalog.Total != 720 {
		t.Fatalf("unexpected artist page %+v", catalog)
	}
	artist := catalog.Items[0]
	if artist.Name != "Glass Harbor" || artist.Tracks != 2 || artist.Plays != 4 || artist.Seconds != 360 ||
		artist.Known != 3 || artist.Estimated != 0 || artist.Cover == nil || artist.Cover.ListenID != albums.Items[0].ListenID {
		t.Fatalf("unexpected artist %+v", artist)
	}

	one := get[artistPage](t, h, "/library/artists?start_date=2026-02-13&end_date=2026-02-14&timezone=UTC&covers=true&sort=recent&limit=1")
	if len(one.Items) != 1 || one.Items[0].Cover == nil || one.Items[0].Cover.Title != "Night Index" {
		t.Fatalf("artist cover included plays outside the selected date range: %+v", one)
	}
}

func TestAlbumSearchPreservesPlayCountsAcrossReleaseNames(t *testing.T) {
	day := parseDate(t, "2026-03-01")
	db := testStore(t, day.Unix())
	w := store.Window{Kind: "initial", From: day, Until: day, Start: day.Unix(), End: day.AddDate(0, 0, 1).Unix()}
	const release = "55fbf75a-9e83-4209-af00-bc710302b817"
	first, alternate := "Album", "Different title"
	commit(t, db, w, []store.ListenInput{
		{PlayedAtUnix: w.Start + 1, Title: "One", Artists: []string{"Band"}, ReleaseMBID: release, Album: &first},
		{PlayedAtUnix: w.Start + 2, Title: "Two", Artists: []string{"Band"}, ReleaseMBID: release, Album: &alternate},
	})
	page := get[store.LibraryPage](t, readHandler(db), "/library/search?kind=albums&q=different")
	if len(page.Items) != 1 || page.Items[0].Name != alternate || page.Items[0].Plays != 2 || page.Items[0].ReleaseMBID != release {
		t.Fatalf("unexpected release with alternate titles: %+v", page)
	}
}

func TestAssetsNegotiateCompressedVersionedBundles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	name := "assets/index-Ab12_dE4.js"
	data := []byte("console.log('viewer');")
	if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	gzipper := gzip.NewWriter(&encoded)
	if _, err := gzipper.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gzipper.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".gz"), encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	for _, encoding := range []string{"gzip, br", "gzip;q=0"} {
		r := httptest.NewRequest(http.MethodGet, "/"+name, nil)
		r.Header.Set("Accept-Encoding", encoding)
		w := httptest.NewRecorder()
		Assets(dir).ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Header().Get("Vary") != "Accept-Encoding" ||
			!strings.Contains(w.Header().Get("Cache-Control"), "immutable") ||
			!strings.Contains(w.Header().Get("Content-Type"), "javascript") {
			t.Fatalf("unexpected static response: %d %v", w.Code, w.Header())
		}
		if encoding == "gzip, br" {
			reader, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(reader)
			reader.Close()
			if err != nil || !bytes.Equal(body, data) || w.Header().Get("Content-Encoding") != "gzip" {
				t.Fatalf("incorrect compressed body: %q, %v", body, err)
			}
		} else if !bytes.Equal(w.Body.Bytes(), data) || w.Header().Get("Content-Encoding") != "" {
			t.Fatal("sent gzip to a client that disabled it")
		}
	}
}
