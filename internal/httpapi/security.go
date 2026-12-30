package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/config"
)

type protection struct {
	origin           *url.URL
	trustedProxies   []netip.Prefix
	listenBrainzHTTP []netip.Prefix
	publicRequests   chan struct{}
	credentials      chan struct{}
	ldapChecks       chan struct{}
	requests         chan struct{}
	receiverRequests chan struct{}
	receiverSubmits  chan struct{}
	uploads          chan struct{}
	genreLookups     chan struct{}
}

func newProtection(cfg config.Config) *protection {
	var origin *url.URL
	if cfg.PublicOrigin != "" {
		origin, _ = url.Parse(cfg.PublicOrigin)
	}
	return &protection{origin: origin, trustedProxies: cfg.TrustedProxies, listenBrainzHTTP: cfg.ListenBrainzHTTP,
		publicRequests: make(chan struct{}, 8), credentials: make(chan struct{}, 4), ldapChecks: make(chan struct{}, 8),
		requests: make(chan struct{}, 24), receiverRequests: make(chan struct{}, 12), receiverSubmits: make(chan struct{}, 2),
		uploads: make(chan struct{}, 2), genreLookups: make(chan struct{}, 4)}
}

func peerAddress(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	addr, _ := netip.ParseAddr(host)
	return addr.WithZone("").Unmap()
}

func (p *protection) trusted(addr netip.Addr) bool {
	return addr.IsValid() && slices.ContainsFunc(p.trustedProxies, func(prefix netip.Prefix) bool {
		return prefix.Contains(addr)
	})
}

func (p *protection) clientIP(r *http.Request) netip.Addr {
	addr := peerAddress(r)
	if !p.trusted(addr) {
		return addr
	}
	chain := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if len(chain) > 4096 || chain == "" {
		return addr
	}
	hops := strings.Split(chain, ",")
	for i := len(hops) - 1; i >= 0 && p.trusted(addr); i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil || hop.Zone() != "" {
			return peerAddress(r)
		}
		addr = hop.Unmap()
	}
	return addr
}

func (p *protection) secureTransport(r *http.Request) bool {
	schemes := r.Header.Values("X-Forwarded-Proto")
	return r.TLS != nil || p.trusted(peerAddress(r)) && len(schemes) == 1 && schemes[0] == "https"
}

func (p *protection) directHTTPPeer(r *http.Request) netip.Addr {
	peer := peerAddress(r)
	if p.trusted(peer) || len(r.Header.Values("Forwarded")) > 0 ||
		len(r.Header.Values("X-Forwarded-For")) > 0 || len(r.Header.Values("X-Forwarded-Proto")) > 0 {
		return netip.Addr{}
	}
	return peer
}

func (p *protection) allowsListenBrainzHTTP(r *http.Request) bool {
	peer := p.directHTTPPeer(r)
	if p.origin == nil && peer.IsLoopback() {
		return true
	}
	return config.PrivateHTTPAddress(peer) && slices.ContainsFunc(p.listenBrainzHTTP, func(prefix netip.Prefix) bool {
		return prefix.Contains(peer)
	})
}

func shortBodyDeadline(w http.ResponseWriter) error {
	return http.NewResponseController(w).SetReadDeadline(time.Now().Add(3 * time.Second))
}

func (p *protection) httpsOrigin() bool {
	return p.origin != nil && p.origin.Scheme == "https"
}

func (p *protection) originFor(r *http.Request) string {
	if p.origin != nil {
		if !strings.EqualFold(r.Host, p.origin.Host) || p.secureTransport(r) != p.httpsOrigin() {
			return ""
		}
		if p.httpsOrigin() || config.PrivateHTTPAddress(p.directHTTPPeer(r)) {
			return p.origin.String()
		}
		return ""
	}
	parsed, err := url.Parse("http://" + r.Host)
	if err != nil || parsed.Host != r.Host || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	host := parsed.Hostname()
	ip, _ := netip.ParseAddr(host)
	if host == "localhost" || ip.IsLoopback() {
		return parsed.String()
	}
	return ""
}

func sameOrigin(r *http.Request, expected string) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origins := r.Header.Values("Origin")
	return len(origins) == 0 || len(origins) == 1 && strings.EqualFold(origins[0], expected)
}

func securityHeaders(w http.ResponseWriter, secure bool) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	if secure {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
}

func trySlot(w http.ResponseWriter, slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "2")
		writeError(w, http.StatusServiceUnavailable, "busy", "foss.fm is busy. Try again in a moment.")
		return false
	}
}
