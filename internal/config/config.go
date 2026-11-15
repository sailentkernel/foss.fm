package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/sailentkernel/maloja-viewer/internal/calendar"
)

type Config struct {
	MalojaURL       *url.URL
	SourceZone      *time.Location
	BasicUser       string
	BasicPassword   string
	DatabasePath    string
	ListenAddr      string
	SyncInterval    time.Duration
	ImportStartDate *time.Time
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
	return config, nil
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
