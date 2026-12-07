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
	"sync"
	"sync/atomic"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/store"
)

const (
	musicBrainz = "https://musicbrainz.org/ws/2/"
	coverArt    = "https://coverartarchive.org/"
	wikidataAPI = "https://www.wikidata.org/w/api.php"
	commonsAPI  = "https://commons.wikimedia.org/w/api.php"
	userAgent   = "foss.fm-artwork-bot/0.1 (+https://github.com/sailentkernel/foss.fm/issues)"
	MaxImage    = 2 << 20
)

var (
	errUnavailable = errors.New("artwork provider unavailable")
	errThumbnail   = errors.New("artwork thumbnail is missing or too large")
)

type ProviderWait struct {
	Host, Reason  string
	Until         time.Time
	alreadyPaused bool
}

func (e *ProviderWait) Error() string { return e.Host + " " + e.Reason }

type artistMatch struct {
	id    string
	until time.Time
}

// Each provider family has a shared, cancellable gate for every account and
// both workers. Wikimedia's Action API and media requests share the same gate.
type requestGate struct {
	slot     chan struct{}
	next     time.Time
	cooldown atomic.Pointer[ProviderWait]
}

func (g *requestGate) throttle(host, reason, header string) error {
	delay := max(time.Minute, retryAfter(header))
	wait := ProviderWait{Host: host, Reason: reason, Until: time.Now().Add(delay)}
	g.cooldown.Store(&wait)
	slog.Warn("artwork provider paused", "host", host, "reason", reason, "retry_at", wait.Until)
	return &wait
}

type Providers struct {
	http      *http.Client
	gap       time.Duration
	music     requestGate
	archive   requestGate
	wikimedia requestGate
	cacheMu   sync.Mutex
	artists   map[string]artistMatch
}

func NewProviders() *Providers {
	p := &Providers{
		gap: 1050 * time.Millisecond, artists: make(map[string]artistMatch),
		music: requestGate{slot: make(chan struct{}, 1)}, archive: requestGate{slot: make(chan struct{}, 1)},
		wikimedia: requestGate{slot: make(chan struct{}, 1)},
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
		gate.next = time.Now().Add(p.gap)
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
	case "www.wikidata.org", "commons.wikimedia.org", "upload.wikimedia.org":
		return &p.wikimedia
	default:
		return nil
	}
}

func (p *Providers) artworkWaits() (album, artist *ProviderWait) {
	now := time.Now()
	music := p.music.cooldown.Load()
	if music != nil && music.Until.After(now) {
		return music, music
	}
	album = p.archive.cooldown.Load()
	if album != nil && !album.Until.After(now) {
		album = nil
	}
	artist = p.wikimedia.cooldown.Load()
	if artist != nil && !artist.Until.After(now) {
		artist = nil
	}
	return album, artist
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
	} else if original != destination {
		// Callers still verify the returned IDs after any same-host redirect.
		return http.ErrUseLastResponse
	}
	if req.URL.Scheme != "https" || !allowedMediaPath(req.URL) {
		return http.ErrUseLastResponse
	}
	req.Header.Del("Referer")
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
	gate := p.gateForHost(host)
	if gate == nil {
		return nil, errUnavailable
	}
	actionAPI := gate == &p.wikimedia && req.URL.Path == "/w/api.php"
	if !allowedMediaPath(req.URL) {
		return nil, nil
	}
	select {
	case gate.slot <- struct{}{}:
		defer func() { <-gate.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if cooldown := gate.cooldown.Load(); cooldown != nil && time.Now().Before(cooldown.Until) {
		wait := *cooldown
		wait.alreadyPaused = true
		return nil, &wait
	}
	if !pause(ctx, time.Until(gate.next)) {
		return nil, ctx.Err()
	}
	started := time.Now()
	gate.next = started.Add(p.gap)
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
	retry := resp.Header.Get("Retry-After")
	reason := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if resp.StatusCode >= 400 && retry != "" || resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode >= http.StatusBadGateway && resp.StatusCode <= http.StatusGatewayTimeout ||
		resp.StatusCode == http.StatusForbidden && (host == "musicbrainz.org" || actionAPI) {
		return nil, gate.throttle(host, reason, retry)
	}
	switch resp.StatusCode {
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
	if err != nil || int64(len(data)) > limit || len(data) == 0 {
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

func allowedMediaPath(link *url.URL) bool {
	return link.Hostname() != "upload.wikimedia.org" || !strings.HasPrefix(link.Path, "/wikipedia/commons/archive/")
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
