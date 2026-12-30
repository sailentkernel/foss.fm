package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	_ "time/tzdata"
)

type Config struct {
	DatabasePath      string
	ListenAddr        string
	PublicOrigin      string
	TrustedProxies    []netip.Prefix
	ListenBrainzHTTP  []netip.Prefix
	AdminUsername     string
	AdminPassword     string
	LDAP              *LDAP
	AudioDBKey        string
	FanartKey         string
	ListenBrainzToken string
}

func Load() (Config, error) {
	return load(os.Getenv)
}

func load(get func(string) string) (Config, error) {
	config := Config{
		DatabasePath:      get("DATABASE_PATH"),
		ListenAddr:        get("LISTEN_ADDR"),
		AdminUsername:     get("VIEWER_ADMIN_USERNAME"),
		AdminPassword:     get("VIEWER_ADMIN_PASSWORD"),
		AudioDBKey:        strings.TrimSpace(get("VIEWER_ARTWORK_AUDIODB_KEY")),
		FanartKey:         strings.TrimSpace(get("VIEWER_ARTWORK_FANART_KEY")),
		ListenBrainzToken: strings.TrimSpace(get("VIEWER_ARTWORK_LISTENBRAINZ_TOKEN")),
	}
	var err error
	if config.ListenAddr == "" {
		config.ListenAddr = "127.0.0.1:8080"
	}
	if config.DatabasePath == "" {
		config.DatabasePath = "/data/dashboard.db"
	}
	if value := strings.TrimSpace(get("VIEWER_PUBLIC_ORIGIN")); value != "" {
		origin, err := url.Parse(value)
		if err != nil || !validOrigin(origin) || origin.User != nil ||
			origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || strings.Contains(value, "#") {
			return Config{}, errors.New("VIEWER_PUBLIC_ORIGIN must be an HTTPS or private HTTP origin without a path")
		}
		// Browsers omit default ports from Host and Origin.
		if origin.Scheme == "http" && origin.Port() == "80" || origin.Scheme == "https" && origin.Port() == "443" {
			origin.Host = strings.TrimSuffix(origin.Host, ":"+origin.Port())
		}
		config.PublicOrigin = origin.String()
	}
	config.TrustedProxies, err = networks("VIEWER_TRUSTED_PROXIES", get("VIEWER_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	config.ListenBrainzHTTP, err = networks("VIEWER_LISTENBRAINZ_HTTP_CIDRS", get("VIEWER_LISTENBRAINZ_HTTP_CIDRS"))
	if err != nil {
		return Config{}, err
	}
	config.LDAP, err = loadLDAP(get)
	if err != nil {
		return Config{}, err
	}
	return config, nil
}

func networks(name, value string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("%s must contain comma-separated CIDR ranges", name)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

var tailscale = netip.MustParsePrefix("100.64.0.0/10")

// PrivateHTTPAddress includes the shared address space used by Tailscale.
func PrivateHTTPAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || tailscale.Contains(ip)
}

var localLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validOrigin(origin *url.URL) bool {
	host := strings.ToLower(origin.Hostname())
	if host == "" || strings.HasSuffix(origin.Host, ":") {
		return false
	}
	if port := origin.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	if origin.Scheme == "https" {
		return true
	}
	if origin.Scheme != "http" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && PrivateHTTPAddress(ip)
	}
	// Match the configured name literally. Never trust DNS answers to authorize a Host.
	if len(host) > 253 || strings.Contains(origin.Host, "[") {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !localLabel.MatchString(label) {
			return false
		}
	}
	if !strings.Contains(host, ".") {
		return host[0] >= 'a' && host[0] <= 'z'
	}
	for _, suffix := range []string{".local", ".lan", ".home.arpa", ".internal", ".ts.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}
