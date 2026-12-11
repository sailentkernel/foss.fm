package ldapauth

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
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
	var id []byte
	err := c.withConnection(ctx, func(conn *ldap.Conn) error {
		entry, err := c.findUser(conn, c.config.UserAttribute, username)
		if err != nil {
			return err
		}
		if err := conn.Bind(entry.DN, password); err != nil {
			if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
				return ErrInvalidCredentials
			}
			return fmt.Errorf("bind LDAP user: %w", err)
		}
		id, err = c.entryID(entry)
		return err
	})
	return id, err
}

// CheckAccess finds the same directory identity even after a username change.
// The configured user filter must also match existing credentials.
func (c *Client) CheckAccess(ctx context.Context, id []byte) error {
	return c.withConnection(ctx, func(conn *ldap.Conn) error {
		entry, err := c.findUser(conn, c.config.IDAttribute, string(id))
		if err != nil {
			return err
		}
		actualID, err := c.entryID(entry)
		if err != nil {
			return err
		}
		if !bytes.Equal(actualID, id) {
			return ErrInvalidCredentials
		}
		return nil
	})
}

func (c *Client) withConnection(ctx context.Context, operation func(*ldap.Conn) error) error {
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.config.Address)
	if err != nil {
		return fmt.Errorf("dial LDAP server: %w", err)
	}
	defer raw.Close()
	deadline, _ := ctx.Deadline()
	if err := raw.SetDeadline(deadline); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()

	var transport net.Conn = raw
	if !c.config.StartTLS {
		secure := tls.Client(raw, c.tls)
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("establish LDAPS: %w", err)
		}
		transport = secure
	}
	conn := ldap.NewConn(transport, !c.config.StartTLS)
	conn.Start()
	defer conn.Close()
	if c.config.StartTLS {
		if err := conn.StartTLS(c.tls); err != nil {
			return fmt.Errorf("establish LDAP StartTLS: %w", err)
		}
	}
	if c.config.BindDN != "" {
		if err := conn.Bind(c.config.BindDN, c.config.BindPassword); err != nil {
			return fmt.Errorf("bind LDAP search account: %w", err)
		}
	}
	return operation(conn)
}

func (c *Client) findUser(conn *ldap.Conn, attribute, value string) (*ldap.Entry, error) {
	filter := "(" + attribute + "=" + ldap.EscapeFilter(value) + ")"
	if c.config.UserFilter != "" {
		filter = "(&" + filter + c.config.UserFilter + ")"
	}
	request := ldap.NewSearchRequest(c.config.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		2, int(loginTimeout/time.Second), false, filter, []string{c.config.IDAttribute, "userAccountControl", "nsAccountLock"}, nil)
	request.EnforceSizeLimit = true
	result, err := conn.Search(request)
	if err != nil {
		return nil, fmt.Errorf("search LDAP users: %w", err)
	}
	if len(result.Referrals) != 0 || len(result.Entries) > 1 {
		return nil, errors.New("LDAP user search returned a referral or multiple entries")
	}
	if len(result.Entries) == 0 {
		return nil, ErrInvalidCredentials
	}
	entry := result.Entries[0]
	if entry.DN == "" {
		return nil, errors.New("LDAP user is missing a distinguished name")
	}
	if flags := entry.GetEqualFoldAttributeValue("userAccountControl"); flags != "" {
		value, err := strconv.ParseUint(flags, 10, 32)
		if err != nil {
			return nil, errors.New("invalid LDAP userAccountControl value")
		}
		if value&2 != 0 { // Active Directory ACCOUNTDISABLE.
			return nil, ErrInvalidCredentials
		}
	}
	if strings.EqualFold(entry.GetEqualFoldAttributeValue("nsAccountLock"), "true") {
		return nil, ErrInvalidCredentials
	}
	return entry, nil
}

func (c *Client) entryID(entry *ldap.Entry) ([]byte, error) {
	ids := entry.GetEqualFoldRawAttributeValues(c.config.IDAttribute)
	if len(ids) != 1 || len(ids[0]) == 0 {
		return nil, errors.New("LDAP user is missing a single stable identifier")
	}
	return ids[0], nil
}
