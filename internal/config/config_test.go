package config

import (
	"testing"
	"time"
)

func TestConfigDefaultsAndValidation(t *testing.T) {
	values := map[string]string{
		"MALOJA_URL":             "https://fixture.test/deployment%2Fname/",
		"MALOJA_SOURCE_TIMEZONE": "+05:30",
		"MALOJA_BASIC_USER":      "fixture",
		"MALOJA_BASIC_PASSWORD":  "synthetic",
	}
	read := func(key string) string { return values[key] }
	cfg, err := load(read)
	if err != nil {
		t.Fatal(err)
	}
	_, offset := time.Now().In(cfg.SourceZone).Zone()
	if cfg.MalojaURL.String() != "https://fixture.test/deployment%2Fname" || offset != 19800 ||
		cfg.DatabasePath != "/data/dashboard.db" || cfg.ListenAddr != ":8080" || cfg.SyncInterval != 10*time.Minute {
		t.Fatal("configuration defaults or source normalization differ")
	}
	for _, input := range []struct{ key, value string }{
		{"MALOJA_URL", "http://fixture.test"},
		{"MALOJA_URL", "https://embedded:secret@fixture.test"},
		{"MALOJA_URL", "https://fixture.test?"},
		{"MALOJA_URL", "https://fixture.test#"},
		{"MALOJA_SOURCE_TIMEZONE", "+24:00"},
		{"MALOJA_SOURCE_TIMEZONE", "Local"},
		{"MALOJA_BASIC_PASSWORD", ""},
		{"SYNC_INTERVAL", "0s"},
		{"SYNC_START_DATE", "2026-02-30"},
	} {
		old := values[input.key]
		values[input.key] = input.value
		if _, err := load(read); err == nil {
			t.Errorf("accepted invalid %s", input.key)
		}
		values[input.key] = old
	}
}

func TestBlankInstallAndIntervalOverride(t *testing.T) {
	cfg, err := load(func(string) string { return "" })
	if err != nil || cfg.MalojaURL != nil || cfg.SourceZone != time.UTC || cfg.SyncInterval != 10*time.Minute {
		t.Fatalf("unexpected blank defaults: %#v, %v", cfg, err)
	}
	cfg, err = load(func(key string) string {
		if key == "SYNC_INTERVAL" {
			return "5m"
		}
		return ""
	})
	if err != nil || cfg.SyncInterval != 5*time.Minute {
		t.Fatalf("legacy interval override: %v, %v", cfg.SyncInterval, err)
	}
}
