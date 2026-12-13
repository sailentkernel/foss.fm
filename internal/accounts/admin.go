package accounts

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

var (
	ErrNoAccount      = errors.New("account not found")
	ErrProtectedAdmin = errors.New("administrator cannot be moderated")
)

// ConfigureAdmin reconciles the deployment-managed account before serving requests.
// An existing account keeps its ID and can retain its current password.
func (s *Store) ConfigureAdmin(ctx context.Context, name, password string) error {
	name = NormalizeUsername(name)
	if (name != "" && !ValidUsername(name)) || (password != "" && !validCredentials(name, password)) {
		return errors.New("set a valid VIEWER_ADMIN_USERNAME and, when setting VIEWER_ADMIN_PASSWORD, use at least 8 characters and at most 512 bytes")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var deletedAdmin string
	if err := tx.QueryRowContext(ctx, "SELECT deleted_admin_username FROM server_settings WHERE id = 1").Scan(&deletedAdmin); err != nil {
		return err
	}
	if name != "" && name == deletedAdmin {
		return tx.Commit()
	}
	if deletedAdmin != "" {
		if _, err := tx.ExecContext(ctx, "UPDATE server_settings SET deleted_admin_username = '' WHERE id = 1"); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM sessions WHERE account_id IN (SELECT id FROM accounts WHERE is_admin = 1 AND username <> ?)`, name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET banned = 1 WHERE is_admin = 1 AND username <> ?", name); err != nil {
		return err
	}
	if name == "" {
		return tx.Commit()
	}

	var id string
	var admin, banned, directoryAccount bool
	var salt, expected []byte
	err = tx.QueryRowContext(ctx, `
		SELECT id, is_admin, banned, salt, password_hash, ldap_id IS NOT NULL FROM accounts WHERE username = ?`, name).
		Scan(&id, &admin, &banned, &salt, &expected, &directoryAccount)
	switch {
	case errors.Is(err, sql.ErrNoRows) && password == "":
		return errors.New("VIEWER_ADMIN_PASSWORD is required to create a new administrator")
	case errors.Is(err, sql.ErrNoRows):
		id, salt = hex.EncodeToString(random(16)), random(16)
	case err != nil:
		return err
	case directoryAccount:
		return errors.New("VIEWER_ADMIN_USERNAME must name a local account")
	case banned && password == "":
		return errors.New("VIEWER_ADMIN_PASSWORD is required to enable a disabled or banned account as administrator")
	}
	hash := expected
	if password != "" {
		hash, err = s.hash(password, salt)
		if err != nil {
			return err
		}
		if expected != nil && subtle.ConstantTimeCompare(hash, expected) != 1 {
			salt = random(16)
			hash, err = s.hash(password, salt)
			if err != nil {
				return err
			}
		}
	}
	if !admin || banned || subtle.ConstantTimeCompare(hash, expected) != 1 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO accounts (id, username, salt, password_hash, is_admin) VALUES (?, ?, ?, ?, 1)
			ON CONFLICT(id) DO UPDATE SET salt = excluded.salt, password_hash = excluded.password_hash, is_admin = 1, banned = 0`,
			id, name, salt, hash); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id = ?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const PageSize = 50

type AccountSummary struct {
	Username string `json:"username"`
	IsAdmin  bool   `json:"is_admin"`
	Banned   bool   `json:"banned"`
}

func ValidUsername(name string) bool { return usernamePattern.MatchString(name) }

func (s *Store) Username(ctx context.Context, id string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT username FROM accounts WHERE id = ?", id).Scan(&name)
	return name, err
}

func (s *Store) List(ctx context.Context, after, prefix string) ([]AccountSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT username, is_admin, banned FROM accounts
		WHERE username > ? AND instr(username, ?) = 1 ORDER BY username LIMIT ?`, after, prefix, PageSize+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]AccountSummary, 0, PageSize)
	for rows.Next() {
		var account AccountSummary
		if err := rows.Scan(&account.Username, &account.IsAdmin, &account.Banned); err != nil {
			return nil, err
		}
		result = append(result, account)
	}
	return result, rows.Err()
}

func (s *Store) SetBan(ctx context.Context, actor, name string, banned bool, now time.Time) (AccountSummary, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AccountSummary{}, err
	}
	defer tx.Rollback()
	account := AccountSummary{Username: name}
	var id string
	err = tx.QueryRowContext(ctx, "SELECT id, is_admin, banned FROM accounts WHERE username = ?", name).
		Scan(&id, &account.IsAdmin, &account.Banned)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return AccountSummary{}, ErrNoAccount
	case err != nil:
		return AccountSummary{}, err
	case account.IsAdmin:
		return AccountSummary{}, ErrProtectedAdmin
	case account.Banned == banned:
		return account, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET banned = ? WHERE id = ?", banned, id); err != nil {
		return AccountSummary{}, err
	}
	action := "account_unbanned"
	if banned {
		action = "account_banned"
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id = ?", id); err != nil {
			return AccountSummary{}, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM listenbrainz_tokens WHERE account_id = ?", id); err != nil {
			return AccountSummary{}, err
		}
	}
	if err := recordEvent(ctx, tx, Event{Event: action, Actor: actor, Detail: name}, now, true); err != nil {
		return AccountSummary{}, err
	}
	account.Banned = banned
	return account, tx.Commit()
}

type ServerSettings struct {
	RegistrationOpen bool  `json:"registration_open"`
	BackgroundPaused bool  `json:"background_paused"`
	OnlineArtwork    bool  `json:"online_artwork"`
	LDAPAccessChecks *bool `json:"ldap_access_checks"`
	ArtworkPaused    bool  `json:"-"`
}

// ServerSettingsUpdate changes only supplied switches. ArtworkPaused belongs to the scheduler.
type ServerSettingsUpdate struct {
	RegistrationOpen *bool
	BackgroundPaused *bool
	OnlineArtwork    *bool
	LDAPAccessChecks *bool
}

func (s ServerSettings) AsUpdate() ServerSettingsUpdate {
	return ServerSettingsUpdate{
		RegistrationOpen: &s.RegistrationOpen, BackgroundPaused: &s.BackgroundPaused,
		OnlineArtwork: &s.OnlineArtwork, LDAPAccessChecks: s.LDAPAccessChecks,
	}
}

const settingsColumns = "registration_open, background_paused, online_artwork, artwork_paused, ldap_access_checks"
const selectSettings = "SELECT " + settingsColumns + " FROM server_settings WHERE id = 1"

func (s *Store) Settings(ctx context.Context) (ServerSettings, error) {
	return scanServerSettings(s.db.QueryRowContext(ctx, selectSettings))
}

func scanServerSettings(row *sql.Row) (ServerSettings, error) {
	var settings ServerSettings
	err := row.Scan(&settings.RegistrationOpen, &settings.BackgroundPaused, &settings.OnlineArtwork, &settings.ArtworkPaused, &settings.LDAPAccessChecks)
	return settings, err
}

func (s *Store) SaveServerSettings(ctx context.Context, actor string, settings ServerSettings, now time.Time) error {
	_, err := s.UpdateServerSettings(ctx, actor, settings.AsUpdate(), now)
	return err
}

// Resolve omitted fields, audit changes and return the worker's settings from
// one transaction. A legacy request must not undo a concurrent artwork change.
func (s *Store) UpdateServerSettings(ctx context.Context, actor string, update ServerSettingsUpdate, now time.Time) (ServerSettings, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ServerSettings{}, err
	}
	defer tx.Rollback()
	settings, err := scanServerSettings(tx.QueryRowContext(ctx, `
		UPDATE server_settings SET registration_open = coalesce(?1, registration_open), background_paused = coalesce(?2, background_paused),
			online_artwork = coalesce(?3, online_artwork), ldap_access_checks = coalesce(?4, ldap_access_checks)
		WHERE id = 1 AND (registration_open <> ?1 OR background_paused <> ?2
			OR online_artwork <> ?3 OR ldap_access_checks <> ?4)
		RETURNING `+settingsColumns, update.RegistrationOpen, update.BackgroundPaused, update.OnlineArtwork, update.LDAPAccessChecks))
	if errors.Is(err, sql.ErrNoRows) {
		// No change, so there is no audit event to write.
		return scanServerSettings(tx.QueryRowContext(ctx, selectSettings))
	}
	if err != nil {
		return ServerSettings{}, err
	}
	event := Event{Event: "server_settings_changed", Actor: actor,
		Detail: fmt.Sprintf("registration_open=%t background_paused=%t online_artwork=%t ldap_access_checks=%t",
			settings.RegistrationOpen, settings.BackgroundPaused, settings.OnlineArtwork, *settings.LDAPAccessChecks)}
	if err := recordEvent(ctx, tx, event, now, true); err != nil {
		return ServerSettings{}, err
	}
	return settings, tx.Commit()
}
