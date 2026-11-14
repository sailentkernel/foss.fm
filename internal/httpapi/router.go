package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sailentkernel/maloja-viewer/internal/store"
	"github.com/sailentkernel/maloja-viewer/internal/syncer"
)

type Reader interface {
	CheckReady(context.Context) error
	LoadSyncCheckpoint(context.Context) (store.Checkpoint, error)
	ListListens(context.Context, store.ListenQuery) (store.ListenPage, error)
	ReadOverview(context.Context, store.Bounds) (store.Overview, error)
	ReadRankings(context.Context, store.Bounds, int) (store.Rankings, error)
	ReadActivity(context.Context, []store.DayBounds, *time.Location) (store.Activity, error)
	ReadComparison(context.Context, store.Bounds, store.Bounds) (store.Comparison, error)
}

type SyncState interface {
	ReadStatus(context.Context) (store.Checkpoint, syncer.Snapshot, error)
}

type api struct {
	db     Reader
	worker SyncState
	now    func() time.Time
}

type endpoint struct {
	keys   string
	handle func(http.ResponseWriter, *http.Request, url.Values)
}

func New(db Reader, worker SyncState, assets http.Handler) http.Handler {
	a := api{db: db, worker: worker, now: time.Now}
	const dates = "start_date end_date timezone"
	routes := map[string]endpoint{
		"/api/v1/health":           {"", a.health},
		"/api/v1/listens/recent":   {"limit cursor", a.recent},
		"/api/v1/sync/status":      {"", a.syncStatus},
		"/api/v1/listens":          {dates + " q limit cursor", a.history},
		"/api/v1/stats/overview":   {dates, a.statsRoute(a.overview)},
		"/api/v1/stats/rankings":   {dates + " limit", a.statsRoute(a.rankings)},
		"/api/v1/stats/activity":   {dates, a.statsRoute(a.activity)},
		"/api/v1/stats/comparison": {dates, a.statsRoute(a.comparison)},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path != "/api" && !strings.HasPrefix(path, "/api/") {
			if assets == nil {
				http.NotFound(w, r)
			} else {
				assets.ServeHTTP(w, r)
			}
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		route, ok := routes[path]
		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "The API route was not found.")
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Use GET for this route.")
			return
		}
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			invalidQuery(w, "The query string is malformed.")
			return
		}
		allowed := strings.Fields(route.keys)
		for key, values := range query {
			if len(values) != 1 {
				invalidQuery(w, "Each query parameter may be supplied only once.")
				return
			}
			found := false
			for _, name := range allowed {
				if name == key {
					found = true
					break
				}
			}
			if !found {
				invalidQuery(w, "This route does not accept one or more query parameters.")
				return
			}
		}
		route.handle(w, r, query)
	})
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "The dashboard could not complete the request.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, struct {
		Error apiError `json:"error"`
	}{apiError{Code: code, Message: message}})
}

func invalidQuery(w http.ResponseWriter, message string) {
	writeError(w, http.StatusBadRequest, "invalid_query", message)
}

func unavailable(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "store_unavailable", "The local history store is unavailable.")
}

func instant(epoch int64) string { return time.Unix(epoch, 0).UTC().Format(time.RFC3339) }

func nullableInstant(epoch *int64) *string {
	if epoch == nil {
		return nil
	}
	text := instant(*epoch)
	return &text
}

type coverage struct {
	From *string `json:"covered_from"`
	To   *string `json:"covered_to"`
}

func wireCoverage(value store.Coverage) coverage {
	return coverage{From: nullableInstant(value.From), To: nullableInstant(value.To)}
}
