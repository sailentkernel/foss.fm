package ldapauth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/go-ldap/ldap/v3"
	"github.com/sailentkernel/navidrome-viewer/internal/config"
)

var ErrInvalidCredentials = errors.New("invalid LDAP credentials")

const loginTimeout = 5 * time.Second

type Client struct {
	config config.LDAP
	tls    *tls.Config
}

func New(cfg config.LDAP) *Client {
	return &Client{
		config: cfg,
		tls:    &tls.Config{ServerName: cfg.ServerName, MinVersion: tls.VersionTLS12},
	}
}

// Authenticate returns the directory's stable identifier for a verified user.
func (c *Client) Authenticate(ctx context.Context, username, password string) ([]byte, error) {
	if password == "" {
		return nil, ErrInvalidCredentials
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.config.Address)
	if err != nil {
		return nil, fmt.Errorf("dial LDAP server: %w", err)
	}
	defer raw.Close()
	deadline, _ := ctx.Deadline()
	if err := raw.SetDeadline(deadline); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()

	var transport net.Conn = raw
	if !c.config.StartTLS {
		secure := tls.Client(raw, c.tls)
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, fmt.Errorf("establish LDAPS: %w", err)
		}
		transport = secure
	}
	conn := ldap.NewConn(transport, !c.config.StartTLS)
	conn.Start()
	defer conn.Close()
	if c.config.StartTLS {
		if err := conn.StartTLS(c.tls); err != nil {
			return nil, fmt.Errorf("establish LDAP StartTLS: %w", err)
		}
	}
	if c.config.BindDN != "" {
		if err := conn.Bind(c.config.BindDN, c.config.BindPassword); err != nil {
			return nil, fmt.Errorf("bind LDAP search account: %w", err)
		}
	}

	filter := "(" + c.config.UserAttribute + "=" + ldap.EscapeFilter(username) + ")"
	if c.config.UserFilter != "" {
		filter = "(&" + filter + c.config.UserFilter + ")"
	}
	request := ldap.NewSearchRequest(c.config.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		2, int(loginTimeout/time.Second), false, filter, []string{c.config.IDAttribute}, nil)
	request.EnforceSizeLimit = true
	result, err := conn.Search(request)
	if errors.Is(err, ldap.ErrSizeLimitExceeded) || ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("search LDAP users: %w", err)
	}
	if len(result.Entries) != 1 || len(result.Referrals) != 0 || result.Entries[0].DN == "" {
		return nil, ErrInvalidCredentials
	}
	entry := result.Entries[0]
	if err := conn.Bind(entry.DN, password); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("bind LDAP user: %w", err)
	}
	ids := entry.GetEqualFoldRawAttributeValues(c.config.IDAttribute)
	if len(ids) != 1 || len(ids[0]) == 0 {
		return nil, errors.New("LDAP user is missing a single stable identifier")
	}
	return ids[0], nil
}
