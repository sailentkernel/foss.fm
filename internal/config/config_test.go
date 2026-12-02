package config

import (
	"strings"
	"testing"
)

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
		cfg.PublicOrigin != "https://viewer.fixture" || cfg.AdminUsername != "operator" || cfg.LDAP != nil ||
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

func TestLDAPConfiguration(t *testing.T) {
	values := map[string]string{
		"VIEWER_LDAP_URL":     "ldaps://directory.fixture",
		"VIEWER_LDAP_BASE_DN": "ou=people,dc=fixture",
	}
	read := func(key string) string { return values[key] }
	cfg, err := load(read)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LDAP == nil || cfg.LDAP.Address != "directory.fixture:636" || cfg.LDAP.StartTLS ||
		cfg.LDAP.UserAttribute != "uid" || cfg.LDAP.IDAttribute != "entryUUID" {
		t.Fatal("LDAP configuration did not apply LDAPS and OpenLDAP defaults")
	}
	for _, invalid := range []struct{ key, value string }{
		{"VIEWER_LDAP_URL", "http://directory.fixture"},
		{"VIEWER_LDAP_URL", "ldap://directory.fixture/ou=people"},
		{"VIEWER_LDAP_URL", "ldaps://directory.fixture:65536"},
		{"VIEWER_LDAP_BASE_DN", ""},
		{"VIEWER_LDAP_BIND_DN", "cn=viewer,dc=fixture"},
		{"VIEWER_LDAP_BIND_PASSWORD", "sample"},
		{"VIEWER_LDAP_USER_ATTRIBUTE", "uid=*"},
		{"VIEWER_LDAP_ID_ATTRIBUTE", "objectGUID,entryUUID"},
		{"VIEWER_LDAP_USER_FILTER", "uid=*"},
	} {
		t.Run(invalid.key+"/"+invalid.value, func(t *testing.T) {
			old := values[invalid.key]
			values[invalid.key] = invalid.value
			defer func() { values[invalid.key] = old }()
			if _, err := load(read); err == nil || !strings.Contains(err.Error(), invalid.key) {
				t.Fatalf("want an error about %s, got %v", invalid.key, err)
			}
		})
	}
	values["VIEWER_LDAP_URL"] = "ldap://directory.fixture"
	values["VIEWER_LDAP_USER_ATTRIBUTE"] = "sAMAccountName"
	values["VIEWER_LDAP_ID_ATTRIBUTE"] = "objectGUID"
	cfg, err = load(read)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LDAP == nil || !cfg.LDAP.StartTLS || cfg.LDAP.Address != "directory.fixture:389" ||
		cfg.LDAP.UserAttribute != "sAMAccountName" || cfg.LDAP.IDAttribute != "objectGUID" {
		t.Fatal("LDAP configuration did not apply StartTLS and the selected attributes")
	}
}
