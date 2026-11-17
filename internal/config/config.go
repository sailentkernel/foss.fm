package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
)

type Config struct {
	MalojaURL             *url.URL
	SourceZone            *time.Location
	BasicUser             string
	BasicPassword         string
	DatabasePath          string
	ListenAddr            string
	SyncInterval          time.Duration
	ImportStartDate       *time.Time
	PublicOrigin          string
	TrustedProxies        []netip.Prefix
	MalojaAllowedNetworks []netip.Prefix
	AdminUsername         string
	AdminPassword         string
}

func Load() (Config, error) {
	return load(os.Getenv)
}

func load(get func(string) string) (Config, error) {
	config := Config{
		DatabasePath:  get("DATABASE_PATH"),
		ListenAddr:    get("LISTEN_ADDR"),
		BasicUser:     get("MALOJA_BASIC_USER"),
		BasicPassword: get("MALOJA_BASIC_PASSWORD"),
		SyncInterval:  10 * time.Minute,
		AdminUsername: get("VIEWER_ADMIN_USERNAME"),
		AdminPassword: get("VIEWER_ADMIN_PASSWORD"),
	}
	var err error
	if value := strings.TrimSpace(get("MALOJA_URL")); value != "" {
		config.MalojaURL, err = ParseURL(value)
		if err != nil {
			return Config{}, fmt.Errorf("MALOJA_URL: %w", err)
		}
	}
	if (config.BasicUser == "") != (config.BasicPassword == "") ||
		(config.BasicUser != "" && (config.MalojaURL == nil || config.MalojaURL.Scheme != "https" || strings.Contains(config.BasicUser, ":"))) {
		return Config{}, errors.New("Maloja Basic authentication requires a username and password and an HTTPS MALOJA_URL")
	}
	zone := strings.TrimSpace(get("MALOJA_SOURCE_TIMEZONE"))
	if zone == "" {
		zone = "UTC"
	}
	config.SourceZone, err = calendar.LoadSourceZone(zone)
	if err != nil {
		return Config{}, fmt.Errorf("MALOJA_SOURCE_TIMEZONE: %w", err)
	}
	if config.ListenAddr == "" {
		config.ListenAddr = ":8080"
	}
	if config.DatabasePath == "" {
		config.DatabasePath = "/data/dashboard.db"
	}
	if value := get("SYNC_INTERVAL"); value != "" {
		config.SyncInterval, err = time.ParseDuration(value)
		if err != nil || config.SyncInterval <= 0 {
			return Config{}, errors.New("SYNC_INTERVAL must be a positive Go duration")
		}
	}
	if value := get("SYNC_START_DATE"); value != "" {
		date, err := calendar.ParseDate(value)
		if err != nil {
			return Config{}, fmt.Errorf("SYNC_START_DATE: %w", err)
		}
		config.ImportStartDate = &date
	}
	if value := strings.TrimSpace(get("VIEWER_PUBLIC_ORIGIN")); value != "" {
		origin, err := url.Parse(value)
		if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
			origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || strings.Contains(value, "#") {
			return Config{}, errors.New("VIEWER_PUBLIC_ORIGIN must be an HTTPS origin without a path, for example https://viewer.example.com")
		}
		config.PublicOrigin = origin.String()
	}
	config.TrustedProxies, err = networks("VIEWER_TRUSTED_PROXIES", get("VIEWER_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	config.MalojaAllowedNetworks, err = networks("VIEWER_MALOJA_ALLOWED_NETWORKS", get("VIEWER_MALOJA_ALLOWED_NETWORKS"))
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

func ParseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	base, err := url.Parse(raw)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") ||
		base.Hostname() == "" || base.User != nil || base.ForceQuery || base.RawQuery != "" ||
		strings.Contains(raw, "#") || len(raw) > 2048 {
		return nil, errors.New("Enter an HTTP or HTTPS Maloja base URL without credentials, a query or a fragment.")
	}
	prefix := strings.TrimRight(base.EscapedPath(), "/")
	base.Path, _ = url.PathUnescape(prefix)
	base.RawPath = prefix
	return base, nil
}
