package accounts

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const listenBrainzPrefix = "lbz_"

var (
	ErrListenBrainzToken       = errors.New("invalid ListenBrainz token")
	ErrLegacyListenBrainzToken = errors.New("legacy ListenBrainz token cannot be revealed")
)

type ListenBrainzKey struct {
	ID        string     `json:"id"`
	Suffix    string     `json:"suffix,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

func (s *Store) CreateListenBrainzKey(ctx context.Context, accountID string, now time.Time) (ListenBrainzKey, error) {
	key, _, err := s.createListenBrainzKey(ctx, accountID, now, false)
	return key, err
}

func (s *Store) RotateListenBrainzToken(ctx context.Context, accountID string, now time.Time) (string, error) {
	_, token, err := s.createListenBrainzKey(ctx, accountID, now, true)
	return token, err
}

func (s *Store) createListenBrainzKey(ctx context.Context, accountID string, now time.Time, replace bool) (ListenBrainzKey, string, error) {
	sealer, err := s.listenBrainzCipher(true)
	if err != nil {
		return ListenBrainzKey{}, "", err
	}
	value := base64.RawURLEncoding.EncodeToString(random(32))
	createdAt := now.UTC().Truncate(time.Second)
	key := ListenBrainzKey{
		ID:        hex.EncodeToString(random(16)),
		Suffix:    value[len(value)-4:],
		CreatedAt: &createdAt,
	}
	sealed := sealer.Seal(nil, nil, []byte(value), []byte(accountID+":"+key.ID))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ListenBrainzKey{}, "", err
	}
	defer tx.Rollback()
	if replace {
		if _, err := tx.ExecContext(ctx, "DELETE FROM listenbrainz_tokens WHERE account_id = ?", accountID); err != nil {
			return ListenBrainzKey{}, "", err
		}
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO listenbrainz_tokens (account_id, id, digest, created_at, suffix, sealed)
		SELECT id, ?, ?, ?, ?, ? FROM accounts WHERE id = ? AND banned = 0`,
		key.ID, digest(value), createdAt.Unix(), key.Suffix, sealed, accountID)
	if err != nil {
		return ListenBrainzKey{}, "", err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return ListenBrainzKey{}, "", err
	}
	if n == 0 {
		return ListenBrainzKey{}, "", ErrListenBrainzToken
	}
	if err := tx.Commit(); err != nil {
		return ListenBrainzKey{}, "", err
	}
	return key, listenBrainzPrefix + value, nil
}

func (s *Store) ListListenBrainzKeys(ctx context.Context, accountID string) ([]ListenBrainzKey, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(suffix, ''), created_at FROM listenbrainz_tokens
		WHERE account_id = ? ORDER BY created_at DESC, rowid DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []ListenBrainzKey{}
	for rows.Next() {
		var key ListenBrainzKey
		var createdAt sql.NullInt64
		if err := rows.Scan(&key.ID, &key.Suffix, &createdAt); err != nil {
			return nil, err
		}
		if createdAt.Valid {
			stamp := time.Unix(createdAt.Int64, 0).UTC()
			key.CreatedAt = &stamp
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (s *Store) RevealListenBrainzKey(ctx context.Context, accountID, keyID string) (string, error) {
	var sealed []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT sealed FROM listenbrainz_tokens t JOIN accounts a ON t.account_id = a.id
		WHERE t.id = ? AND t.account_id = ? AND a.banned = 0`, keyID, accountID).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrListenBrainzToken
	}
	if err != nil {
		return "", err
	}
	if sealed == nil {
		return "", ErrLegacyListenBrainzToken
	}
	sealer, err := s.listenBrainzCipher(false)
	if err != nil {
		return "", err
	}
	value, err := sealer.Open(nil, nil, sealed, []byte(accountID+":"+keyID))
	if err != nil {
		return "", err
	}
	return listenBrainzPrefix + string(value), nil
}

func (s *Store) DeleteListenBrainzKey(ctx context.Context, accountID, keyID string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM listenbrainz_tokens WHERE account_id = ? AND id = ?", accountID, keyID)
	return err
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
		SELECT a.id, a.username,
			CASE WHEN (SELECT ldap_access_checks FROM server_settings WHERE id = 1) THEN a.ldap_id END
		FROM listenbrainz_tokens t JOIN accounts a ON t.account_id = a.id
		WHERE t.digest = ? AND a.banned = 0`, hash).Scan(&profile.ID, &profile.Username, &profile.LDAPCheckID)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrListenBrainzToken
	}
	return profile, err
}

func (s *Store) HasListenBrainzToken(ctx context.Context, id string) (active bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM listenbrainz_tokens WHERE account_id = ?)", id).Scan(&active)
	return
}

// Keep the encryption key separate from the database used for token validation.
func (s *Store) listenBrainzCipher(create bool) (cipher.AEAD, error) {
	path := filepath.Join(s.root, "listenbrainz.key")
	key, err := os.ReadFile(path)
	if create && errors.Is(err, os.ErrNotExist) {
		key, err = createListenBrainzCipherKey(path)
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid ListenBrainz encryption key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func createListenBrainzCipherKey(path string) ([]byte, error) {
	// Publish only a complete key, even when the CLI and server both issue keys.
	file, err := os.CreateTemp(filepath.Dir(path), ".listenbrainz-key-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()

	key := random(32)
	if _, err := file.Write(key); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(file.Name(), path); errors.Is(err, os.ErrExist) {
		return os.ReadFile(path)
	} else if err != nil {
		return nil, err
	}
	return key, nil
}
