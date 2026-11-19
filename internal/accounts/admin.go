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
// Website accounts are never promoted, even if the configured name matches one.
func (s *Store) ConfigureAdmin(ctx context.Context, name, password string) error {
	name = NormalizeUsername(name)
	if (name != "" || password != "") && !validCredentials(name, password, 15) {
		return errors.New("VIEWER_ADMIN_USERNAME and VIEWER_ADMIN_PASSWORD must specify a valid username and a password of 15 or more characters up to 512 bytes")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
	var admin, banned bool
	var salt, expected []byte
	err = tx.QueryRowContext(ctx, `
		SELECT id, is_admin, banned, salt, password_hash FROM accounts WHERE username = ?`, name).
		Scan(&id, &admin, &banned, &salt, &expected)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		id, salt = hex.EncodeToString(random(16)), random(16)
	case err != nil:
		return err
	case !admin:
		return errors.New("VIEWER_ADMIN_USERNAME is already used by a website account; choose a different username")
	}
	hash, err := s.hash(password, salt)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(hash, expected) != 1 || banned {
		if expected != nil {
			// Change the salt and revoke all sessions when rotating credentials.
			salt = random(16)
			hash, err = s.hash(password, salt)
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO accounts (id, username, salt, password_hash, is_admin) VALUES (?, ?, ?, ?, 1)
			ON CONFLICT(id) DO UPDATE SET salt = excluded.salt, password_hash = excluded.password_hash, banned = 0`,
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
	if err := recordEvent(ctx, tx, Event{Event: action, Actor: actor, Detail: name}, now); err != nil {
		return AccountSummary{}, err
	}
	account.Banned = banned
	return account, tx.Commit()
}

type ServerSettings struct {
	RegistrationOpen bool `json:"registration_open"`
	BackgroundPaused bool `json:"background_paused"`
}

func (s *Store) Settings(ctx context.Context) (ServerSettings, error) {
	var settings ServerSettings
	err := s.db.QueryRowContext(ctx, "SELECT registration_open, background_paused FROM server_settings WHERE id = 1").
		Scan(&settings.RegistrationOpen, &settings.BackgroundPaused)
	return settings, err
}

func (s *Store) SaveServerSettings(ctx context.Context, actor string, settings ServerSettings, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		UPDATE server_settings SET registration_open = ?1, background_paused = ?2
		WHERE id = 1 AND (registration_open <> ?1 OR background_paused <> ?2)`, settings.RegistrationOpen, settings.BackgroundPaused)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	event := Event{Event: "server_settings_changed", Actor: actor,
		Detail: fmt.Sprintf("registration_open=%t background_paused=%t", settings.RegistrationOpen, settings.BackgroundPaused)}
	if err := recordEvent(ctx, tx, event, now); err != nil {
		return err
	}
	return tx.Commit()
}
