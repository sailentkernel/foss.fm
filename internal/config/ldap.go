package config

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

type LDAP struct {
	Address       string
	ServerName    string
	StartTLS      bool
	BaseDN        string
	BindDN        string
	BindPassword  string
	UserAttribute string
	IDAttribute   string
	UserFilter    string
}

var ldapAttribute = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]*$`)

func loadLDAP(get func(string) string) (*LDAP, error) {
	rawURL := strings.TrimSpace(get("VIEWER_LDAP_URL"))
	if rawURL == "" {
		return nil, nil
	}
	server, err := url.Parse(rawURL)
	if err != nil || (server.Scheme != "ldap" && server.Scheme != "ldaps") ||
		server.Hostname() == "" || server.User != nil || (server.Path != "" && server.Path != "/") ||
		server.RawQuery != "" || server.ForceQuery || strings.Contains(rawURL, "#") {
		return nil, errors.New("VIEWER_LDAP_URL must be an ldap:// or ldaps:// server URL without credentials or a search base")
	}
	port := server.Port()
	if port == "" {
		port = "636"
		if server.Scheme == "ldap" {
			port = "389"
		}
	} else if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return nil, errors.New("VIEWER_LDAP_URL must contain a valid port")
	}
	cfg := &LDAP{
		Address:       net.JoinHostPort(server.Hostname(), port),
		ServerName:    server.Hostname(),
		StartTLS:      server.Scheme == "ldap",
		BaseDN:        get("VIEWER_LDAP_BASE_DN"),
		BindDN:        get("VIEWER_LDAP_BIND_DN"),
		BindPassword:  get("VIEWER_LDAP_BIND_PASSWORD"),
		UserAttribute: strings.TrimSpace(get("VIEWER_LDAP_USER_ATTRIBUTE")),
		IDAttribute:   strings.TrimSpace(get("VIEWER_LDAP_ID_ATTRIBUTE")),
		UserFilter:    strings.TrimSpace(get("VIEWER_LDAP_USER_FILTER")),
	}
	if dn, err := ldap.ParseDN(cfg.BaseDN); err != nil || len(dn.RDNs) == 0 {
		return nil, errors.New("VIEWER_LDAP_BASE_DN must be a non-empty distinguished name")
	}
	if (cfg.BindDN == "") != (cfg.BindPassword == "") {
		return nil, errors.New("set both VIEWER_LDAP_BIND_DN and VIEWER_LDAP_BIND_PASSWORD for authenticated searches")
	}
	if cfg.UserAttribute == "" {
		cfg.UserAttribute = "uid"
	}
	if !ldapAttribute.MatchString(cfg.UserAttribute) {
		return nil, errors.New("VIEWER_LDAP_USER_ATTRIBUTE must be an LDAP attribute name")
	}
	if cfg.IDAttribute == "" {
		cfg.IDAttribute = "entryUUID"
	}
	if !ldapAttribute.MatchString(cfg.IDAttribute) {
		return nil, errors.New("VIEWER_LDAP_ID_ATTRIBUTE must be an LDAP attribute name")
	}
	if cfg.UserFilter != "" {
		if _, err := ldap.CompileFilter(cfg.UserFilter); err != nil {
			return nil, errors.New("VIEWER_LDAP_USER_FILTER must be a valid LDAP search filter")
		}
	}
	return cfg, nil
}
