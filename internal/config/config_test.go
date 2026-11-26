package config

import "testing"

func TestConfigDefaultsAndValidation(t *testing.T) {
	values := map[string]string{
		"VIEWER_PUBLIC_ORIGIN":   "https://viewer.fixture",
		"VIEWER_TRUSTED_PROXIES": "10.0.0.1/24,::1/128",
		"VIEWER_ADMIN_USERNAME":  "operator",
	}
	read := func(key string) string { return values[key] }
	cfg, err := load(read)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabasePath != "/data/dashboard.db" || cfg.ListenAddr != "127.0.0.1:8080" ||
		cfg.PublicOrigin != "https://viewer.fixture" || cfg.AdminUsername != "operator" ||
		len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0].String() != "10.0.0.0/24" {
		t.Fatalf("unexpected configuration: %+v", cfg)
	}
	for _, input := range []struct{ key, value string }{
		{"VIEWER_PUBLIC_ORIGIN", "http://viewer.fixture"},
		{"VIEWER_PUBLIC_ORIGIN", "https://viewer.fixture/subpath"},
		{"VIEWER_PUBLIC_ORIGIN", "https://viewer.fixture?"},
		{"VIEWER_TRUSTED_PROXIES", "0.0.0.0/0"},
		{"VIEWER_TRUSTED_PROXIES", "10.0.0.1"},
	} {
		old := values[input.key]
		values[input.key] = input.value
		if _, err := load(read); err == nil {
			t.Errorf("accepted invalid %s", input.key)
		}
		values[input.key] = old
	}
}
