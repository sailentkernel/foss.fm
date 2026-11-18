// Command server serves synthetic Maloja history for local backend verification.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	_ "time/tzdata"
)

type track struct {
	Title   string   `json:"title"`
	Artists []string `json:"artists"`
	Album   *album   `json:"album"`
	Length  int      `json:"length"`
}

type album struct {
	Title   string   `json:"albumtitle"`
	Artists []string `json:"artists"`
}

type scrobble struct {
	Time     int64 `json:"time"`
	Track    track `json:"track"`
	Duration *int  `json:"duration"`
}

func seconds(value int) *int { return &value }

func fixtureRows(times []int64) []scrobble {
	release := &album{"Folded Maps", []string{"Glass Harbor"}}
	return []scrobble{
		{times[0], track{"Paper Satellites", []string{"Glass Harbor", "North Circuit"}, release, 180}, seconds(120)},
		{times[1], track{"Quiet Relay", []string{"Glass Harbor"}, nil, 210}, nil},
		{times[2], track{"Paper Satellites", []string{"North Circuit", "Glass Harbor"}, release, 180}, seconds(150)},
	}
}

func main() {
	zone, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		log.Fatal(err)
	}
	now, err := time.Parse(time.RFC3339, os.Getenv("FIXTURE_NOW"))
	if err != nil {
		log.Fatal("set FIXTURE_NOW to a fixed RFC 3339 instant")
	}
	today := calendar.Date(now, zone)
	yesterday := today.AddDate(0, 0, -1)
	noon := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 12, 0, 0, 0, zone)
	rows := fixtureRows([]int64{noon.Unix(), calendar.Boundary(today, zone).Unix() - 1, now.Unix()})
	prefix := strings.TrimRight(os.Getenv("FIXTURE_PREFIX"), "/") + "/apis/mlj_1/"
	failFile := os.Getenv("FIXTURE_FAIL_PAGE_FILE")
	editFile := os.Getenv("FIXTURE_EDIT_FILE")
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+prefix+"test", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET "+prefix+"serverinfo", func(w http.ResponseWriter, _ *http.Request) {
		write(w, http.StatusOK, map[string]any{
			"name": "Fixture Maloja", "version": []string{"3", "2", "6"}, "versionstring": "3.2.6",
			"db_status": map[string]bool{"healthy": true, "rebuildinprogress": false, "complete": true},
		})
	})
	mux.HandleFunc("GET "+prefix+"scrobbles", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		from, startErr := time.Parse("2006/01/02", q.Get("from"))
		until, endErr := time.Parse("2006/01/02", q.Get("until"))
		all := !q.Has("from") && !q.Has("until")
		page, pageErr := strconv.Atoi(q.Get("page"))
		size, sizeErr := strconv.Atoi(q.Get("perpage"))
		reverse := q.Get("reverse")
		if (!all && (startErr != nil || endErr != nil || until.Before(from))) || pageErr != nil ||
			sizeErr != nil || page < 0 || size < 1 || size > 5000 || (reverse != "yes" && reverse != "no") {
			write(w, http.StatusBadRequest, map[string]any{"status": "error"})
			return
		}
		start, end := calendar.Boundary(from, zone).Unix(), calendar.Boundary(until.AddDate(0, 0, 1), zone).Unix()
		matches := make([]scrobble, 0, len(rows))
		_, editErr := os.Stat(editFile)
		edit := editFile != "" && editErr == nil
		for i, row := range rows {
			if edit && i == 1 {
				continue
			}
			if edit && i == 0 {
				row.Track.Title = "Paper Satellites (Edit)"
			}
			if all || (start <= row.Time && row.Time < end) {
				matches = append(matches, row)
			}
		}
		log.Printf("scrobbles from=%s until=%s page=%d perpage=%d", q.Get("from"), q.Get("until"), page, size)
		if _, err := os.Stat(failFile); failFile != "" && err == nil {
			if page == 1 {
				write(w, http.StatusServiceUnavailable, map[string]any{"status": "error"})
				return
			}
			for len(matches) < size {
				matches = append(matches, scrobble{start, track{"Fixture Padding", []string{"Synthetic Artist"}, nil, 0}, nil})
			}
		}
		sort.SliceStable(matches, func(i, j int) bool {
			if reverse == "no" {
				return matches[i].Time < matches[j].Time
			}
			return matches[i].Time > matches[j].Time
		})
		items := matches[len(matches):]
		if page <= len(matches)/size {
			offset := page * size
			items = matches[offset:min(len(matches), offset+size)]
		}
		var next, prev *string
		if len(items) == size {
			q.Set("page", strconv.Itoa(page+1))
			value := r.URL.Path + "?" + q.Encode()
			next = &value
		}
		if page > 0 {
			q.Set("page", strconv.Itoa(page-1))
			value := r.URL.Path + "?" + q.Encode()
			prev = &value
		}
		write(w, http.StatusOK, map[string]any{
			"status": "ok", "list": items,
			"pagination": map[string]any{"page": page, "perpage": size, "next_page": next, "prev_page": prev},
		})
	})
	addr := os.Getenv("FIXTURE_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:42010"
	}
	log.Printf("Maloja fixture listening on %s%s", addr, prefix)
	log.Fatal((&http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}

func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
