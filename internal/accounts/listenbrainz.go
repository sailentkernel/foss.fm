package accounts

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
)

const listenBrainzPrefix = "lbz_"

var ErrListenBrainzToken = errors.New("invalid ListenBrainz token")

func (s *Store) RotateListenBrainzToken(ctx context.Context, id string) (string, error) {
	value := base64.RawURLEncoding.EncodeToString(random(32))
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO listenbrainz_tokens (account_id, digest)
		SELECT id, ?2 FROM accounts WHERE id = ?1 AND banned = 0
		ON CONFLICT (account_id) DO UPDATE SET digest = excluded.digest`, id, digest(value))
	if err != nil {
		return "", err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrListenBrainzToken
	}
	return listenBrainzPrefix + value, nil
}

func (s *Store) RevokeListenBrainzToken(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM listenbrainz_tokens WHERE account_id = ?", id)
	return err
}

func (s *Store) ListenBrainzAccount(ctx context.Context, token string) (Profile, error) {
	value, ok := strings.CutPrefix(token, listenBrainzPrefix)
	if !ok {
		return Profile{}, ErrListenBrainzToken
	}
	hash := digest(value)
	if hash == nil {
		return Profile{}, ErrListenBrainzToken
	}
	var profile Profile
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username FROM listenbrainz_tokens JOIN accounts ON account_id = id
		WHERE digest = ? AND banned = 0`, hash).Scan(&profile.ID, &profile.Username)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrListenBrainzToken
	}
	return profile, err
}

func (s *Store) HasListenBrainzToken(ctx context.Context, id string) (active bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM listenbrainz_tokens WHERE account_id = ?)", id).Scan(&active)
	return
}
