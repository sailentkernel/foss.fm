package artwork

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const (
	musicBrainz     = "https://musicbrainz.org/ws/2/"
	coverArt        = "https://coverartarchive.org/"
	wikidataAPI     = "https://www.wikidata.org/w/api.php"
	listenBrainzAPI = "https://api.listenbrainz.org/1/metadata/lookup/"
	commonsAPI      = "https://commons.wikimedia.org/w/api.php"
	userAgent       = "foss.fm-artwork-bot/0.1 (+https://github.com/sailentkernel/foss.fm/issues)"
	MaxImage        = 2 << 20
)

var (
	errUnavailable = errors.New("artwork provider unavailable")
	errThumbnail   = errors.New("artwork thumbnail is missing or too large")
)

type ProviderWait struct {
	Host, Reason string
	Until        time.Time
}

func (e *ProviderWait) Error() string { return e.Host + " " + e.Reason }

// Each provider family has a shared, cancellable gate for every account and
// both workers. Commons metadata and media requests share one gate.
type requestGate struct {
	slot     chan struct{}
	minGap   time.Duration
	next     time.Time
	cooldown atomic.Pointer[ProviderWait]
	penalty  uint
	healthy  int
	busy     uint
}

// Back off on MusicBrainz rate-limit responses, then move toward the normal
// spacing after sustained successful requests. All fields are guarded by slot.
func (g *requestGate) observeMusicStatus(status int, zone string) {
	switch status {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		if zone != "global" && zone != "search" {
			g.penalty = min(2, g.penalty+1)
			g.healthy = 0
		}
	case http.StatusOK, http.StatusNotFound, http.StatusGone:
		g.busy = 0
		if g.penalty != 0 {
			g.healthy++
			if g.healthy == 8 {
				g.penalty--
				g.healthy = 0
			}
		}
	default:
		g.healthy = 0
	}
}

func (g *requestGate) throttle(host, reason, header string) error {
	return g.waitFor(host, reason, max(time.Minute, retryAfter(header)))
}

func (g *requestGate) throttleMusic(host, reason, header, zone string, status int) error {
	delay := retryAfter(header)
	switch zone {
	case "global", "search", "per-ip", "user-agent", "per-user-agent":
		reason += " (" + zone + ")"
	}
	if (status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable) &&
		(zone == "global" || zone == "search") && delay > 0 && delay < time.Minute {
		// Respect the advertised delay for an isolated busy response. Back
		// off further if successive probes still find the service overloaded.
		delay = max(delay, min(time.Minute, (2*time.Second)<<g.busy))
		g.busy = min(5, g.busy+1)
		return g.waitFor(host, reason, delay)
	}
	return g.throttle(host, reason, header)
}

func (g *requestGate) waitFor(host, reason string, delay time.Duration) error {
	wait := ProviderWait{Host: host, Reason: reason, Until: time.Now().Add(delay)}
	g.cooldown.Store(&wait)
	slog.Warn("artwork provider paused", "host", host, "reason", reason, "retry_at", wait.Until)
	return &wait
}

type Providers struct {
	http              *http.Client
	gap               time.Duration
	music             requestGate
	archive           requestGate
	wikidata          requestGate
	commons           requestGate
	listenBrainz      requestGate
	artists           metadataCache[string]
	albums            metadataCache[mbRelease]
	verifiedAlbums    metadataCache[mbRelease]
	releaseMetadata   metadataCache[mbRelease]
	groupMetadata     metadataCache[mbGroup]
	audioDB           requestGate
	fanart            requestGate
	listenBrainzToken string
	audioDBKey        string
	fanartKey         string
	audioArtists      metadataCache[audioArtist]
	audioAlbums       metadataCache[[]audioAlbum]
	fanartAlbums      metadataCache[fanartCatalog]
	wikiArtists       metadataCache[wikiMatch]
	artistRelations   metadataCache[mbArtist]
	listenReleases    metadataCache[listenRelease]
	coverMisses       metadataCache[struct{}]
}

func NewProviders() *Providers {
	return NewProvidersWithCredentials("", "", "")
}

func NewProvidersWithCredentials(audioDBKey, fanartKey, listenBrainzToken string) *Providers {
	p := &Providers{
		gap:   1050 * time.Millisecond,
		music: requestGate{slot: make(chan struct{}, 1)}, archive: requestGate{slot: make(chan struct{}, 1)},
		wikidata:     requestGate{slot: make(chan struct{}, 1)},
		commons:      requestGate{slot: make(chan struct{}, 1)},
		listenBrainz: requestGate{slot: make(chan struct{}, 1)},
		audioDB:      requestGate{slot: make(chan struct{}, 1), minGap: 2100 * time.Millisecond},
		fanart:       requestGate{slot: make(chan struct{}, 1)},
		audioDBKey:   audioDBKey, fanartKey: fanartKey, listenBrainzToken: listenBrainzToken,
	}
	p.http = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if err := artworkRedirect(req, via); err != nil {
			return err
		}
		// fetch holds this gate until the response is consumed, including redirects.
		gate := p.gateForHost(via[0].URL.Hostname())
		if !pause(req.Context(), time.Until(gate.next)) {
			return req.Context().Err()
		}
		gate.next = time.Now().Add(max(p.gap, gate.minGap) << gate.penalty)
		return nil
	}}
	return p
}

func (p *Providers) gateForHost(host string) *requestGate {
	switch host {
	case "musicbrainz.org":
		return &p.music
	case "coverartarchive.org":
		return &p.archive
	case "www.wikidata.org":
		return &p.wikidata
	case "commons.wikimedia.org", "upload.wikimedia.org", "thumb.wikimedia.org":
		return &p.commons
	case "api.listenbrainz.org":
		return &p.listenBrainz
	case "www.theaudiodb.com", "theaudiodb.com", "r2.theaudiodb.com":
		return &p.audioDB
	case "webservice.fanart.tv", "assets.fanart.tv":
		return &p.fanart
	default:
		return nil
	}
}

func (g *requestGate) activeWait() *ProviderWait {
	if wait := g.cooldown.Load(); wait != nil && wait.Until.After(time.Now()) {
		return wait
	}
	return nil
}

// Continue through eligible providers and remember when an incomplete
// lookup can make progress again.
type lookupErrors struct {
	err  error
	wait *ProviderWait
}

func (e *lookupErrors) add(err error) {
	if err == nil || errors.Is(err, errThumbnail) {
		return
	}
	var wait *ProviderWait
	if errors.As(err, &wait) {
		if e.wait == nil || wait.Until.Before(e.wait.Until) {
			e.wait = wait
		}
		return
	}
	e.err = err
}

func (e lookupErrors) retry() error {
	if e.wait != nil {
		return e.wait
	}
	return e.err
}

func artworkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 5 || req.URL.User != nil || req.URL.Port() != "" {
		return http.ErrUseLastResponse
	}
	original, destination := via[0].URL.Hostname(), req.URL.Hostname()
	if original == "coverartarchive.org" && (destination == "archive.org" || strings.HasSuffix(destination, ".archive.org")) {
		// Cover Art Archive still returns some legacy http:// Location URLs.
		if req.URL.Scheme == "http" {
			req.URL.Scheme = "https"
		}
	} else if original != destination && !(audioDBHost(original) && audioDBHost(destination)) &&
		!(commonsMediaHost(original) && commonsMediaHost(destination)) {
		// Callers still verify the returned IDs after any same-host redirect.
		return http.ErrUseLastResponse
	}
	if req.URL.Scheme != "https" || !allowedMediaPath(req.URL) {
		return http.ErrUseLastResponse
	}
	req.Header.Del("Referer")
	// The metadata token is only sent to the configured ListenBrainz endpoint.
	req.Header.Del("Authorization")
	req.Header.Del("api-key")
	return nil
}

func (p *Providers) Resolve(ctx context.Context, item store.ArtworkSubject) (store.ArtworkResult, error) {
	if item.Kind == "album" {
		return p.album(ctx, item)
	}
	return p.artist(ctx, item)
}

func (p *Providers) getJSON(ctx context.Context, endpoint string, query url.Values, result any) (bool, error) {
	if len(query) != 0 {
		endpoint += "?" + query.Encode()
	}
	body, err := p.fetch(ctx, endpoint, "application/json", 2<<20)
	if err != nil || body == nil {
		return false, err
	}
	if err := json.Unmarshal(body, result); err != nil {
		return false, errUnavailable
	}
	return true, nil
}

func (p *Providers) fetch(ctx context.Context, endpoint, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errUnavailable
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	host := req.URL.Hostname()
	switch host {
	case "webservice.fanart.tv":
		req.Header.Set("api-key", p.fanartKey)
	case "api.listenbrainz.org":
		req.Header.Set("Authorization", "Token "+p.listenBrainzToken)
	}
	gate := p.gateForHost(host)
	if gate == nil {
		return nil, errUnavailable
	}
	actionAPI := (gate == &p.wikidata || gate == &p.commons) && req.URL.Path == "/w/api.php"
	if !allowedMediaPath(req.URL) {
		return nil, nil
	}
	select {
	case gate.slot <- struct{}{}:
		defer func() { <-gate.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if wait := gate.activeWait(); wait != nil {
		return nil, wait
	}
	if !pause(ctx, time.Until(gate.next)) {
		return nil, ctx.Err()
	}
	started := time.Now()
	gate.next = started.Add(max(p.gap, gate.minGap) << gate.penalty)
	if actionAPI {
		defer func() {
			if time.Since(started) > time.Second {
				gate.next = time.Now().Add(5 * time.Second)
			}
		}()
	}
	resp, err := p.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reason := "connection failed"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "request timed out"
		}
		return nil, gate.throttle(host, reason, "")
	}
	defer resp.Body.Close()
	zone := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-RateLimit-Zone")))
	if gate == &p.music {
		gate.observeMusicStatus(resp.StatusCode, zone)
	}
	retry := resp.Header.Get("Retry-After")
	status := resp.StatusCode
	credentialed := gate == &p.audioDB || gate == &p.fanart || gate == &p.listenBrainz
	serverError := status >= http.StatusInternalServerError
	denied := status == http.StatusForbidden || status == http.StatusUnauthorized
	if denied && credentialed {
		return nil, gate.waitFor(host, fmt.Sprintf("HTTP %d", status), max(time.Hour, retryAfter(retry)))
	}
	if gate == &p.listenBrainz && (status == http.StatusTooManyRequests || resp.Header.Get("X-RateLimit-Remaining") == "0") {
		reset := retryAfter(resp.Header.Get("X-RateLimit-Reset-In"))
		if reset == 0 {
			if epoch, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
				reset = max(0, time.Until(time.Unix(epoch, 0)))
			}
		}
		delay := max(reset, retryAfter(retry))
		if delay == 0 {
			delay = time.Minute
		}
		wait := gate.waitFor(host, fmt.Sprintf("HTTP %d (rate limit)", status), delay)
		if status != http.StatusOK {
			return nil, wait
		}
	}
	if status >= 400 && retry != "" || status == http.StatusTooManyRequests || serverError || denied {
		reason := fmt.Sprintf("HTTP %d", status)
		if gate == &p.music {
			return nil, gate.throttleMusic(host, reason, retry, zone, status)
		}
		return nil, gate.throttle(host, reason, retry)
	}
	switch status {
	case http.StatusNotFound, http.StatusGone:
		if host == "coverartarchive.org" && resp.Request != nil && resp.Request.URL.Hostname() != host {
			return nil, errThumbnail
		}
		return nil, nil
	case http.StatusOK:
	default:
		return nil, errUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if limit == MaxImage && int64(len(data)) > limit {
		return nil, errThumbnail
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, gate.throttle(host, "response interrupted", "")
	}
	if int64(len(data)) > limit || len(data) == 0 {
		return nil, errUnavailable
	}
	if actionAPI {
		var envelope struct {
			Error struct{ Code string }
		}
		if json.Unmarshal(data, &envelope) == nil {
			switch envelope.Error.Code {
			case "maxlag", "ratelimited":
				return nil, gate.throttle(host, envelope.Error.Code, retry)
			case "":
			default:
				return nil, errUnavailable
			}
		}
	}
	return data, nil
}

func commonsMediaHost(host string) bool {
	return host == "thumb.wikimedia.org" || host == "upload.wikimedia.org"
}

func allowedMediaPath(link *url.URL) bool {
	switch link.Hostname() {
	case "thumb.wikimedia.org":
		return strings.HasPrefix(link.Path, "/wikipedia/commons/thumb/")
	case "upload.wikimedia.org":
		return !strings.HasPrefix(link.Path, "/wikipedia/commons/archive/")
	default:
		return true
	}
}

func (p *Providers) image(ctx context.Context, endpoint string) ([]byte, string, error) {
	data, err := p.fetch(ctx, endpoint, "image/jpeg, image/png", MaxImage)
	return data, ImageMIME(data), err
}

// ImageMIME permits bounded raster images for both cached and local artwork.
func ImageMIME(data []byte) string {
	if len(data) == 0 || len(data) > MaxImage {
		return ""
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width <= 0 || cfg.Height <= 0 ||
		int64(cfg.Width)*int64(cfg.Height) > 16_000_000 {
		return ""
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return ""
	}
	return "image/" + format
}

func retryAfter(value string) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(date))
	}
	return 0
}

func pause(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
