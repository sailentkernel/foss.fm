package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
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

var fixedOffset = regexp.MustCompile(`^[+-][0-9]{2}:[0-9]{2}$`)

func Load() (Config, error) {
	return load(os.Getenv)
}

func load(get func(string) string) (Config, error) {
	config := Config{
		DatabasePath:  get("DATABASE_PATH"),
		ListenAddr:    get("LISTEN_ADDR"),
		BasicUser:     get("MALOJA_BASIC_USER"),
		BasicPassword: get("MALOJA_BASIC_PASSWORD"),
		SyncInterval:  5 * time.Minute,
	}
	rawURL := get("MALOJA_URL")
	base, err := url.Parse(rawURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") ||
		base.Hostname() == "" || base.User != nil || base.ForceQuery || base.RawQuery != "" ||
		strings.Contains(rawURL, "#") {
		return Config{}, errors.New("MALOJA_URL must be an HTTP or HTTPS base URL without credentials, query or fragment")
	}
	prefix := strings.TrimRight(base.EscapedPath(), "/")
	base.Path, _ = url.PathUnescape(prefix)
	base.RawPath = prefix
	config.MalojaURL = base
	if (config.BasicUser == "") != (config.BasicPassword == "") ||
		(config.BasicUser != "" && (base.Scheme != "https" || strings.Contains(config.BasicUser, ":"))) {
		return Config{}, errors.New("Maloja Basic authentication requires a username and password and an HTTPS MALOJA_URL")
	}
	config.SourceZone, err = sourceZone(get("MALOJA_SOURCE_TIMEZONE"))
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

func sourceZone(name string) (*time.Location, error) {
	if !fixedOffset.MatchString(name) {
		return calendar.LoadZone(name)
	}
	hours, _ := strconv.Atoi(name[1:3])
	minutes, _ := strconv.Atoi(name[4:])
	if hours > 23 || minutes > 59 {
		return nil, errors.New("invalid timezone offset")
	}
	offset := (hours*60 + minutes) * 60
	if name[0] == '-' {
		offset = -offset
	}
	if offset == 0 {
		return time.UTC, nil
	}
	return time.FixedZone(name, offset), nil
}
