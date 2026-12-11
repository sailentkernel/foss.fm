package accounts

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

//go:embed 001_admin.sql
var adminSchema string

//go:embed 002_profile.sql
var profileSchema string

//go:embed 003_listenbrainz.sql
var listenBrainzSchema string

//go:embed 004_social_profiles.sql
var socialProfileSchema string

//go:embed 005_account_deletions.sql
var accountDeletionSchema string

//go:embed 006_activity_retention.sql
var activityRetentionSchema string

//go:embed 007_ldap.sql
var ldapSchema string

//go:embed 008_listenbrainz_keys.sql
var listenBrainzKeySchema string

//go:embed 009_online_artwork.sql
var artworkSchema string

//go:embed 010_artwork_backfill.sql
var artworkBackfillSchema string

//go:embed 011_artwork_progress.sql
var artworkProgressSchema string

//go:embed 012_artwork_pause.sql
var artworkPauseSchema string

//go:embed 013_artwork_pipeline.sql
var artworkPipelineSchema string

//go:embed 014_ldap_access_checks.sql
var ldapAccessChecksSchema string

const SessionLifetime = 30 * 24 * time.Hour
const passwordIterations = 600_000

var (
	ErrInvalid      = errors.New("invalid username or password")
	ErrTaken        = errors.New("username unavailable")
	ErrSession      = errors.New("invalid session")
	ErrBusy         = errors.New("authentication busy")
	ErrClosed       = errors.New("registration closed")
	usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,31}$`)
)

type Profile struct {
	ID            string `json:"-"`
	LDAPCheckID   []byte `json:"-"`
	Username      string `json:"username"`
	Bio           string `json:"bio"`
	AvatarVersion int64  `json:"avatar_version"`
	HasAvatar     bool   `json:"has_avatar"`
	IsAdmin       bool   `json:"is_admin"`
}

type Store struct {
	db        *sql.DB
	root      string
	hashSlots chan struct{}
}

func Open(ctx context.Context, databasePath string) (*Store, error) {
	root, err := filepath.Abs(databasePath + ".accounts")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(root, 0700); err != nil {
		return nil, err
	}
	options := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)", "journal_mode(WAL)"}}
	dsn := url.URL{Scheme: "file", Path: filepath.Join(root, "accounts.db"), RawQuery: options.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	// Serialize SQLite writers and bound contention across auth and schedules.
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, root: root, hashSlots: make(chan struct{}, 4)}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, adminSchema); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.ExecContext(ctx, profileSchema); err != nil {
			return err
		}
		fallthrough
	case 2:
		if _, err := tx.ExecContext(ctx, listenBrainzSchema); err != nil {
			return err
		}
		fallthrough
	case 3:
		if _, err := tx.ExecContext(ctx, socialProfileSchema); err != nil {
			return err
		}
		fallthrough
	case 4:
		if _, err := tx.ExecContext(ctx, accountDeletionSchema); err != nil {
			return err
		}
		fallthrough
	case 5:
		if _, err := tx.ExecContext(ctx, activityRetentionSchema); err != nil {
			return err
		}
		fallthrough
	case 6:
		if _, err := tx.ExecContext(ctx, ldapSchema); err != nil {
			return err
		}
		fallthrough
	case 7, 8:
		// Both feature branches used version 8. Detect each migration so an
		// upgrade preserves existing keys and the saved artwork setting.
		var hasKeys, hasArtwork bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM pragma_table_info('listenbrainz_tokens') WHERE name = 'sealed'),
				EXISTS (SELECT 1 FROM pragma_table_info('server_settings') WHERE name = 'online_artwork')
		`).Scan(&hasKeys, &hasArtwork); err != nil {
			return err
		}
		if !hasKeys {
			if _, err := tx.ExecContext(ctx, listenBrainzKeySchema); err != nil {
				return err
			}
		}
		if !hasArtwork {
			if _, err := tx.ExecContext(ctx, artworkSchema); err != nil {
				return err
			}
		}
		fallthrough
	case 9:
		if _, err := tx.ExecContext(ctx, artworkBackfillSchema); err != nil {
			return err
		}
		fallthrough
	case 10:
		if _, err := tx.ExecContext(ctx, artworkProgressSchema); err != nil {
			return err
		}
		fallthrough
	case 11:
		if _, err := tx.ExecContext(ctx, artworkPauseSchema); err != nil {
			return err
		}
		fallthrough
	case 12:
		if _, err := tx.ExecContext(ctx, artworkPipelineSchema); err != nil {
			return err
		}
		fallthrough
	case 13:
		if _, err := tx.ExecContext(ctx, ldapAccessChecksSchema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version = 14"); err != nil {
			return err
		}
	case 14:
	default:
		return fmt.Errorf("unsupported account schema version %d", version)
	}
	return tx.Commit()
}

func (s *Store) Close() error                    { return s.db.Close() }
func (s *Store) Ready(ctx context.Context) error { return s.db.PingContext(ctx) }

// HistoryPath only takes IDs generated during account creation or read from the account DB.
func (s *Store) HistoryPath(id string) string {
	return filepath.Join(s.root, id, "history.db")
}

func NormalizeUsername(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func (s *Store) hash(password string, salt []byte) ([]byte, error) {
	select {
	case s.hashSlots <- struct{}{}:
		defer func() { <-s.hashSlots }()
	default:
		return nil, ErrBusy
	}
	return pbkdf2.Key(sha256.New, password, salt, passwordIterations, 32)
}

func (s *Store) Register(ctx context.Context, username, password, oldToken string, now time.Time) (Profile, string, error) {
	if !validCredentials(username, password) {
		return Profile{}, "", ErrInvalid
	}
	profile := Profile{ID: hex.EncodeToString(random(16)), Username: username}
	salt := random(16)
	hash, err := s.hash(password, salt)
	if err != nil {
		return Profile{}, "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, "", err
	}
	defer tx.Rollback()
	var deletedAdmin string
	var open bool
	if err := tx.QueryRowContext(ctx, "SELECT registration_open, deleted_admin_username FROM server_settings WHERE id = 1").Scan(&open, &deletedAdmin); err != nil {
		return Profile{}, "", err
	}
	if !open {
		return Profile{}, "", ErrClosed
	}
	if username == deletedAdmin {
		return Profile{}, "", ErrTaken
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO accounts(id, username, salt, password_hash) VALUES (?, ?, ?, ?)
		ON CONFLICT(username) DO NOTHING`, profile.ID, username, salt, hash)
	if err != nil {
		return Profile{}, "", err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if err == nil {
			err = ErrTaken
		}
		return Profile{}, "", err
	}
	token, err := issue(ctx, tx, profile.ID, oldToken, now)
	if err != nil {
		return Profile{}, "", err
	}
	return profile, token, tx.Commit()
}

func validCredentials(username, password string) bool {
	return ValidUsername(username) && utf8.RuneCountInString(password) >= 8 && len(password) <= 512
}

func (s *Store) Login(ctx context.Context, username, password, oldToken string, now time.Time) (Profile, string, error) {
	if !usernamePattern.MatchString(username) || len(password) > 512 {
		return Profile{}, "", ErrInvalid
	}
	var p Profile
	var salt, expected []byte
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, avatar_version, avatar IS NOT NULL, is_admin, bio, salt, password_hash
		FROM accounts WHERE username = ? AND banned = 0 AND ldap_id IS NULL`, username).
		Scan(&p.ID, &p.Username, &p.AvatarVersion, &p.HasAvatar, &p.IsAdmin, &p.Bio, &salt, &expected)
	if errors.Is(err, sql.ErrNoRows) {
		// Do equivalent expensive work for an unknown well-formed username.
		salt, expected = make([]byte, 16), make([]byte, 32)
	} else if err != nil {
		return Profile{}, "", err
	}
	hash, err := s.hash(password, salt)
	if err != nil {
		return Profile{}, "", err
	}
	if subtle.ConstantTimeCompare(hash, expected) != 1 || p.ID == "" {
		return Profile{}, "", ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, "", err
	}
	defer tx.Rollback()
	// A ban or admin credential change may have committed while hashing.
	var active bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM accounts WHERE id = ? AND banned = 0 AND password_hash = ?)`,
		p.ID, expected).Scan(&active); err != nil {
		return Profile{}, "", err
	}
	if !active {
		return Profile{}, "", ErrInvalid
	}
	token, err := issue(ctx, tx, p.ID, oldToken, now)
	if err != nil {
		return Profile{}, "", err
	}
	return p, token, tx.Commit()
}

func random(size int) []byte {
	value := make([]byte, size)
	rand.Read(value)
	return value
}

func digest(token string) []byte {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return nil
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != 32 {
		return nil
	}
	sum := sha256.Sum256(raw)
	return sum[:]
}

func issue(ctx context.Context, tx *sql.Tx, id, oldToken string, now time.Time) (string, error) {
	if previous := digest(oldToken); previous != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE digest = ?", previous); err != nil {
			return "", err
		}
	}
	// Retain up to 20 browser sessions per account.
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM sessions WHERE digest IN (
			SELECT digest FROM sessions WHERE account_id = ? ORDER BY expires_at DESC LIMIT -1 OFFSET 19
		)`, id); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(random(32))
	_, err := tx.ExecContext(ctx, "INSERT INTO sessions VALUES (?, ?, ?)", digest(token), id, now.Add(SessionLifetime).Unix())
	return token, err
}

func (s *Store) Session(ctx context.Context, token string, now time.Time) (Profile, error) {
	key := digest(token)
	if key == nil {
		return Profile{}, ErrSession
	}
	var p Profile
	err := s.db.QueryRowContext(ctx, `
		SELECT a.id, a.username, a.avatar_version, a.avatar IS NOT NULL, a.is_admin, a.bio,
			CASE WHEN (SELECT ldap_access_checks FROM server_settings WHERE id = 1) THEN a.ldap_id END
		FROM sessions AS s JOIN accounts AS a ON a.id = s.account_id
		WHERE s.digest = ? AND s.expires_at > ? AND a.banned = 0`, key, now.Unix()).
		Scan(&p.ID, &p.Username, &p.AvatarVersion, &p.HasAvatar, &p.IsAdmin, &p.Bio, &p.LDAPCheckID)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrSession
	}
	return p, err
}

func (s *Store) Logout(ctx context.Context, token string) error {
	if key := digest(token); key != nil {
		_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE digest = ?", key)
		return err
	}
	return nil
}

func (s *Store) Profile(ctx context.Context, username string) (Profile, error) {
	var p Profile
	err := s.db.QueryRowContext(ctx, "SELECT id, username, avatar_version, avatar IS NOT NULL, is_admin, bio FROM accounts WHERE username = ?", username).
		Scan(&p.ID, &p.Username, &p.AvatarVersion, &p.HasAvatar, &p.IsAdmin, &p.Bio)
	return p, err
}

func (s *Store) PutBio(ctx context.Context, id, bio string) (Profile, error) {
	var profile Profile
	err := s.db.QueryRowContext(ctx, `
		UPDATE accounts SET bio = ? WHERE id = ? AND banned = 0
		RETURNING id, username, avatar_version, avatar IS NOT NULL, is_admin, bio`, bio, id).
		Scan(&profile.ID, &profile.Username, &profile.AvatarVersion, &profile.HasAvatar, &profile.IsAdmin, &profile.Bio)
	return profile, err
}

func (s *Store) PutAvatar(ctx context.Context, id, mediaType string, image []byte) (Profile, error) {
	var profile Profile
	err := s.db.QueryRowContext(ctx, `
		UPDATE accounts SET avatar = ?, avatar_type = ?, avatar_version = avatar_version + 1
		WHERE id = ? AND banned = 0
		RETURNING id, username, avatar_version, avatar IS NOT NULL, is_admin, bio`, image, mediaType, id).
		Scan(&profile.ID, &profile.Username, &profile.AvatarVersion, &profile.HasAvatar, &profile.IsAdmin, &profile.Bio)
	return profile, err
}

func (s *Store) Avatar(ctx context.Context, id string) ([]byte, string, error) {
	var image []byte
	var mediaType string
	err := s.db.QueryRowContext(ctx, "SELECT avatar, coalesce(avatar_type, '') FROM accounts WHERE id = ?", id).Scan(&image, &mediaType)
	return image, mediaType, err
}
