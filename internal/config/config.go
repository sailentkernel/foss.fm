package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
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
		if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
			origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || strings.Contains(value, "#") {
			return Config{}, errors.New("VIEWER_PUBLIC_ORIGIN must be an HTTPS origin without a path, for example https://fossfm.example.com")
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
