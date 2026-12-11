package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/config"
	"github.com/sailentkernel/navidrome-viewer/internal/ldapauth"
	"github.com/sailentkernel/navidrome-viewer/internal/store"
	"github.com/sailentkernel/navidrome-viewer/internal/viewer"
)

type Reader interface {
	ReadBreakdown(context.Context, store.Bounds, *store.DayBounds, []string) (store.Breakdown, error)
	ReadArtistMap(context.Context, store.Bounds, int) (store.ArtistMap, error)
	ReadArtistTracks(context.Context, store.Bounds, string, int, int) (store.ArtistTracks, error)
	CheckReady(context.Context) error
	LoadHistoryStatus(context.Context) (store.HistoryStatus, error)
	ListListens(context.Context, store.ListenQuery) (store.ListenPage, error)
	ReadMusicProfile(context.Context, store.ListenQuery, int, int) (store.MusicProfile, error)
	ListCollection(context.Context, store.ListenQuery, bool) (store.CollectionPage, error)
	BrowseAlbums(context.Context, store.CatalogQuery) (store.CatalogAlbums, error)
	BrowseArtists(context.Context, store.CatalogQuery) (store.CatalogArtists, error)
	SearchLibrary(context.Context, store.LibraryQuery) (store.LibraryPage, error)
	ReadVelocity(context.Context, []store.DayBounds, []string) (store.Velocity, error)
	ReadOverview(context.Context, store.Bounds) (store.Overview, error)
	ReadRankings(context.Context, store.Bounds, int) (store.Rankings, error)
	ReadActivity(context.Context, []store.DayBounds, ...string) (store.Activity, error)
	ReadComparison(context.Context, store.Bounds, store.Bounds) (store.Comparison, error)
}

type api struct {
	db         Reader
	viewer     *viewer.Viewer
	source     *viewer.Source
	now        func() time.Time
	accounts   *viewer.Accounts
	profile    accounts.Profile
	protection *protection
	directory  ldapAuthenticator
}

type endpoint struct {
	keys   string
	handle func(api, http.ResponseWriter, *http.Request, url.Values)
	source bool
}

func New(app *viewer.Accounts, cfg config.Config, assets http.Handler) http.Handler {
	a := api{accounts: app, now: time.Now, protection: newProtection(cfg)}
	if cfg.LDAP != nil {
		a.directory = ldapauth.New(*cfg.LDAP)
	}
	return a.handler(assets)
}

func (a api) handler(assets http.Handler) http.Handler {
	const dates = "start_date end_date timezone"
	const historyFilters = dates + " q artist album track"
	routes := map[string]map[string]endpoint{
		"/api/v1/health":                {"GET": {"", api.health, false}},
		"/api/v1/listens/recent":        {"GET": {"limit cursor", api.recent, true}},
		"/api/v1/listens":               {"GET": {historyFilters + " limit cursor exclude", api.history, true}},
		"/api/v1/listens/collection":    {"GET": {dates + " cursor mode", api.collection, true}},
		"/api/v1/library/profile":       {"GET": {dates + " artist album track album_offset", api.musicProfile, true}},
		"/api/v1/library/albums":        {"GET": {dates + " sort limit offset", statsRoute(false, api.browseAlbums), true}},
		"/api/v1/library/artists":       {"GET": {dates + " sort limit offset covers positive_only", statsRoute(false, api.browseArtists), true}},
		"/api/v1/library/search":        {"GET": {"q kind sort limit offset", api.searchLibrary, true}},
		"/api/v1/stats/breakdown":       {"GET": {dates + " mode exclude", statsRoute(true, api.breakdown), true}},
		"/api/v1/stats/artist-map":      {"GET": {dates + " limit", statsRoute(false, api.artistMap), true}},
		"/api/v1/library/artist-tracks": {"GET": {dates + " artist limit offset", statsRoute(false, api.artistTracks), true}},
		"/api/v1/stats/velocity":        {"GET": {dates + " artists", api.velocity, true}},
		"/api/v1/stats/overview":        {"GET": {dates, statsRoute(false, api.overview), true}},
		"/api/v1/stats/rankings":        {"GET": {dates + " limit", statsRoute(false, api.rankings), true}},
		"/api/v1/stats/activity":        {"GET": {dates + " detail", statsRoute(true, api.activity), true}},
		"/api/v1/stats/comparison":      {"GET": {dates, statsRoute(true, api.comparison), true}},
		"/api/v1/settings":              {"GET": {"", api.getSettings, false}, "PUT": {"", api.saveSettings, false}},
		"/api/v1/history/status":        {"GET": {"", api.historyStatus, true}},
		"/api/v1/artwork/lookup":        {"POST": {"", api.lookupArtwork, true}},
		"/api/v1/artwork/override":      {"PUT": {"", api.overrideArtwork, true}},
		"/api/v1/artwork/image":         {"GET": {"source_id key revision", api.artworkImage, true}},
	}
	if a.accounts != nil {
		routes["/api/v1/listenbrainz/token"] = map[string]endpoint{"GET": {"", api.listenBrainzTokenStatus, false}, "POST": {"", api.rotateListenBrainzToken, false}, "DELETE": {"", api.revokeListenBrainzToken, false}}
		routes["/api/v1/listenbrainz/tokens"] = map[string]endpoint{
			"GET": {"", api.listListenBrainzKeys, false}, "POST": {"", api.createListenBrainzKey, false}, "DELETE": {"id", api.deleteListenBrainzKey, false},
		}
		routes["/api/v1/listenbrainz/tokens/secret"] = map[string]endpoint{"GET": {"id", api.revealListenBrainzKey, false}}
		routes["/api/v1/history/import"] = map[string]endpoint{"POST": {"format", api.importHistory, false}}
		routes["/api/v1/history/export"] = map[string]endpoint{"GET": {historyFilters + " format", api.exportHistory, true}}
		routes["/api/v1/history/listen"] = map[string]endpoint{
			"PUT": {"id", api.updateListen, true}, "DELETE": {"id", api.deleteListen, true},
		}
		routes["/api/v1/library/artist-genres"] = map[string]endpoint{"POST": {"", api.artistGenres, true}}
		routes["/api/v1/auth/login"] = map[string]endpoint{"POST": {"", api.login, false}}
		routes["/api/v1/auth/register"] = map[string]endpoint{"POST": {"", api.register, false}}
		routes["/api/v1/auth/session"] = map[string]endpoint{"GET": {"", api.me, false}}
		routes["/api/v1/auth/account"] = map[string]endpoint{"DELETE": {"", api.deleteOwnAccount, false}}
		routes["/api/v1/auth/logout"] = map[string]endpoint{"POST": {"", api.logout, false}}
		routes["/api/v1/auth/profile"] = map[string]endpoint{"PUT": {"", api.saveBio, false}}
		routes["/api/v1/auth/avatar"] = map[string]endpoint{"GET": {"", api.avatar, false}, "PUT": {"", api.saveAvatar, false}}
		routes["/api/v1/profiles/visibility"] = map[string]endpoint{"GET": {"", api.profileVisibility, false}, "PUT": {"", api.saveProfileVisibility, false}}
		routes["/api/v1/profiles/directory"] = map[string]endpoint{"GET": {"prefix after", api.profileDirectory, false}}
		routes["/api/v1/profiles/view"] = map[string]endpoint{"GET": {"username view", api.viewProfile, false}}
		routes["/api/v1/profiles/avatar"] = map[string]endpoint{"GET": {"username version", api.sharedAvatar, false}}
		routes["/api/v1/profiles/connections"] = map[string]endpoint{"GET": {"username kind after", api.profileConnections, false}}
		routes["/api/v1/profiles/network"] = map[string]endpoint{"GET": {"kind after", api.ownConnections, false}}
		routes["/api/v1/profiles/follow"] = map[string]endpoint{"PUT": {"", api.followProfile, false}}
		routes["/api/v1/admin/accounts"] = map[string]endpoint{"GET": {"after prefix", api.adminAccounts, false}, "PUT": {"", api.adminBan, false}, "DELETE": {"", api.adminDeleteAccount, false}}
		routes["/api/v1/admin/logs"] = map[string]endpoint{"GET": {"before", api.adminLogs, false}}
		routes["/api/v1/admin/artwork"] = map[string]endpoint{
			"GET": {"", api.adminArtwork, false}, "POST": {"", api.backfillArtwork, false},
			"DELETE": {"", api.pauseArtwork, false},
		}
		routes["/api/v1/admin/settings"] = map[string]endpoint{"GET": {"", api.adminSettings, false}, "PUT": {"", api.saveAdminSettings, false}}
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if a.accounts != nil && strings.HasPrefix(path, "/1/") {
			a.serveListenBrainz(w, r)
			return
		}
		isAPI := path == "/api" || strings.HasPrefix(path, "/api/")
		if a.protection != nil {
			origin := a.protection.originFor(r)
			securityHeaders(w, a.protection.origin != nil && origin != "")
			if path != "/api/v1/health" && origin == "" {
				w.Header().Set("Cache-Control", "no-store")
				writeError(w, http.StatusForbidden, "forbidden", "Open foss.fm from its configured origin.")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r, origin) {
				w.Header().Set("Cache-Control", "no-store")
				writeError(w, http.StatusForbidden, "forbidden", "Use foss.fm from its own origin.")
				return
			}
		}
		if !isAPI {
			if a.accounts != nil && (path == "/admin" || path == "/admin/") {
				profile, err := a.accounts.Store.Session(r.Context(), a.token(r), a.now())
				setRequestActor(w, profile.Username)
				status := http.StatusOK
				switch {
				case errors.Is(err, accounts.ErrSession):
					status = http.StatusUnauthorized
				case err != nil:
					status = http.StatusServiceUnavailable
				case !profile.IsAdmin:
					status = http.StatusForbidden
				}
				servePage(w, r, assets, status)
			} else if assets != nil {
				assets.ServeHTTP(w, r)
			} else {
				http.NotFound(w, r)
			}
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		methods, ok := routes[path]
		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "The API route was not found.")
			return
		}
		route, ok := methods[r.Method]
		if !ok {
			allowed := make([]string, 0, len(methods))
			for method := range methods {
				allowed = append(allowed, method)
			}
			slices.Sort(allowed)
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "The method is not supported for this route.")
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
		target := a
		admin := strings.HasPrefix(path, "/api/v1/admin/")
		profiles := strings.HasPrefix(path, "/api/v1/profiles/")
		if a.accounts != nil && path != "/api/v1/health" {
			switch {
			case path == "/api/v1/auth/register" || path == "/api/v1/auth/login":
				if err := shortBodyDeadline(w); err != nil && !errors.Is(err, http.ErrNotSupported) {
					unavailable(w)
					return
				}
				if !trySlot(w, a.protection.credentials) {
					return
				}
				defer func() { <-a.protection.credentials }()
			case path == "/api/v1/profiles/avatar" || path == "/api/v1/profiles/connections" ||
				path == "/api/v1/profiles/view" && r.Header.Get("X-Viewer-Account") == "":
				if !trySlot(w, a.protection.publicRequests) {
					return
				}
				defer func() { <-a.protection.publicRequests }()
				if path == "/api/v1/profiles/view" {
					profile, err := a.session(r)
					if err != nil && !errors.Is(err, accounts.ErrSession) {
						unavailable(w)
						return
					}
					target.profile = profile
					setRequestActor(w, profile.Username)
				}
			default:
				profile, ok := a.authenticate(w, r)
				if !ok {
					return
				}
				setRequestActor(w, profile.Username)
				target.profile = profile
				if admin && !profile.IsAdmin {
					writeError(w, http.StatusForbidden, "admin_required", "This area is restricted to the foss.fm administrator.")
					return
				}
				if !trySlot(w, a.protection.requests) {
					return
				}
				defer func() { <-a.protection.requests }()
			}
		}
		if target.profile.ID != "" && !admin && !profiles && !strings.HasPrefix(path, "/api/v1/auth/") && !strings.HasPrefix(path, "/api/v1/listenbrainz/") {
			v, release, err := a.accounts.Acquire(r.Context(), target.profile.ID)
			if err != nil {
				if strings.HasPrefix(path, "/api/v1/artwork/") {
					artworkUnavailable(w, "open_history", err)
					return
				}
				if path == "/api/v1/history/import" && errors.Is(err, store.ErrStorageLimit) {
					writeError(w, http.StatusInsufficientStorage, "storage_limit", historyStorageMessage)
					return
				}
				unavailable(w)
				return
			}
			defer release()
			target.viewer = v
		}
		if route.source && target.viewer != nil {
			source, release := target.viewer.Active()
			defer release()
			target.source, target.db = source, source.DB
		}
		route.handle(target, w, r, query)
	})
	if a.accounts == nil {
		return handler
	}
	return a.logRequests(handler, routes, assets)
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
	if response, ok := w.(*requestResponse); ok {
		response.code = code
	}
	writeJSON(w, status, struct {
		Error apiError `json:"error"`
	}{apiError{Code: code, Message: message}})
}

func invalidQuery(w http.ResponseWriter, message string) {
	writeError(w, http.StatusBadRequest, "invalid_query", message)
}

func readJSON(w http.ResponseWriter, r *http.Request, size int64, value any) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		writeError(w, http.StatusForbidden, "forbidden", "Use foss.fm from its own origin.")
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host != r.Host {
			writeError(w, http.StatusForbidden, "forbidden", "Use foss.fm from its own origin.")
			return false
		}
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		invalidQuery(w, "Send a JSON request body.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, size)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil || decoder.Decode(new(any)) != io.EOF {
		invalidQuery(w, "The JSON request body is invalid or too large.")
		return false
	}
	return true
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
