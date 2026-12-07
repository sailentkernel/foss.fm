package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
)

type requestResponse struct {
	http.ResponseWriter
	status    int
	code      string
	operation string
	actor     string
}

func (w *requestResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *requestResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *requestResponse) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func setRequestActor(w http.ResponseWriter, actor string) {
	if response, ok := w.(*requestResponse); ok {
		response.actor = actor
	}
}

func (a api) logRequests(next http.Handler, routes map[string]map[string]endpoint, assets http.Handler) http.Handler {
	// Event names are fixed by the logger. Rejected anonymous requests share
	// one sample per event type, regardless of client address or request URL.
	var mu sync.Mutex
	lastAnonymous := make(map[string]time.Time)
	record := func(r *http.Request, event accounts.Event) {
		if event.Status >= 400 && event.Actor == "" {
			now := a.now()
			mu.Lock()
			last, recorded := lastAnonymous[event.Event]
			if recorded && now.Sub(last) < time.Minute && !now.Before(last) {
				mu.Unlock()
				return
			}
			lastAnonymous[event.Event] = now
			mu.Unlock()
		}
		a.recordRequest(r, event)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := &requestResponse{ResponseWriter: w}
		path := r.URL.Path
		_, knownAPI := routes[path]
		route := "page"
		if knownAPI || path == "/" || path == "/admin" || path == "/admin/" {
			route = path
		} else if strings.HasPrefix(path, "/1/") {
			switch path {
			case "/1/validate-token", "/1/submit-listens", "/1/playing-now/delete":
				route = path
			default:
				route = "/1/"
			}
		} else if path == "/api" || strings.HasPrefix(path, "/api/") {
			route = "api"
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				record(r, accounts.Event{Event: "server_error", Actor: response.actor, Detail: route + " internal_error", Status: http.StatusInternalServerError})
				if response.status != 0 {
					panic(http.ErrAbortHandler)
				}
				if strings.HasPrefix(path, "/1/") {
					listenBrainzError(response, http.StatusInternalServerError, "foss.fm could not complete the request.")
				} else if knownAPI || route == "api" {
					response.Header().Set("Cache-Control", "no-store")
					writeError(response, http.StatusInternalServerError, "internal_error", "foss.fm could not complete the request.")
				} else {
					servePage(response, r, assets, http.StatusInternalServerError)
				}
				return
			}
			event := ""
			switch {
			case response.status >= 500:
				event = "server_error"
			case route == "/api/v1/auth/login":
				event = "sign_in"
			case route == "/api/v1/auth/register":
				event = "registration"
			case route == "/api/v1/auth/logout" && response.status == http.StatusNoContent:
				event = "sign_out"
			case response.status == http.StatusForbidden:
				event = "access_denied"
			case response.status == http.StatusNotFound && route != "/api/v1/auth/avatar" && route != "/api/v1/artwork/image":
				event = "not_found"
			case response.status >= 200 && response.status < 300 && r.Method == http.MethodPut && route == "/api/v1/settings":
				event = "history_settings_saved"
			}
			if event != "" {
				detail := route
				if response.code != "" {
					detail += " " + response.code
				}
				if response.operation != "" {
					detail += " " + response.operation
				}
				record(r, accounts.Event{Event: event, Actor: response.actor, Detail: detail, Status: response.status})
			}
		}()
		next.ServeHTTP(response, r)
	})
}

func (a api) recordRequest(r *http.Request, event accounts.Event) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Second)
	defer cancel()
	a.accounts.Store.Record(ctx, event, a.now())
}
