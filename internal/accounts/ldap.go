package accounts

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

func (s *Store) UsesLocalLogin(ctx context.Context, username string) (bool, error) {
	var local bool
	err := s.db.QueryRowContext(ctx, `
		SELECT deleted_admin_username = ?1
		    OR EXISTS(SELECT 1 FROM accounts WHERE username = ?1 AND ldap_id IS NULL)
		FROM server_settings WHERE id = 1`, username).Scan(&local)
	return local, err
}

// LoginLDAP provisions an account on the first verified directory login.
func (s *Store) LoginLDAP(ctx context.Context, username string, id []byte, oldToken string, now time.Time) (Profile, string, error) {
	if !ValidUsername(username) || len(id) == 0 {
		return Profile{}, "", ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, "", err
	}
	defer tx.Rollback()

	var profile Profile
	var banned bool
	err = tx.QueryRowContext(ctx, `
		SELECT id, username, avatar_version, avatar IS NOT NULL, bio, banned
		FROM accounts WHERE ldap_id = ?`, id).
		Scan(&profile.ID, &profile.Username, &profile.AvatarVersion, &profile.HasAvatar, &profile.Bio, &banned)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		profile, err = createLDAPAccount(ctx, tx, username, id)
		if err != nil {
			return Profile{}, "", err
		}
	case err != nil:
		return Profile{}, "", err
	case banned:
		return Profile{}, "", ErrInvalid
	}
	token, err := issue(ctx, tx, profile.ID, oldToken, now)
	if err != nil {
		return Profile{}, "", err
	}
	return profile, token, tx.Commit()
}

func createLDAPAccount(ctx context.Context, tx *sql.Tx, username string, id []byte) (Profile, error) {
	var registrationOpen bool
	var deletedAdmin string
	if err := tx.QueryRowContext(ctx, "SELECT registration_open, deleted_admin_username FROM server_settings WHERE id = 1").
		Scan(&registrationOpen, &deletedAdmin); err != nil {
		return Profile{}, err
	}
	if username == deletedAdmin {
		return Profile{}, ErrInvalid
	}
	if !registrationOpen {
		return Profile{}, ErrClosed
	}
	profile := Profile{ID: hex.EncodeToString(random(16)), Username: username}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO accounts(id, username, salt, password_hash, ldap_id) VALUES (?, ?, X'', X'', ?)
		ON CONFLICT(username) DO NOTHING`, profile.ID, username, id)
	if err != nil {
		return Profile{}, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if err == nil {
			err = ErrInvalid
		}
		return Profile{}, err
	}
	return profile, nil
}

// RevokeLDAPAccess removes both kinds of credentials after the directory
// confirms the account is ineligible. A directory outage leaves them intact.
func (s *Store) RevokeLDAPAccess(ctx context.Context, profile Profile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const account = `SELECT a.id FROM accounts a JOIN server_settings s ON s.id = 1
		WHERE a.id = ? AND a.ldap_id = ? AND s.ldap_access_checks = 1`
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id IN ("+account+")", profile.ID, profile.LDAPCheckID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM listenbrainz_tokens WHERE account_id IN ("+account+")", profile.ID, profile.LDAPCheckID); err != nil {
		return err
	}
	return tx.Commit()
}
