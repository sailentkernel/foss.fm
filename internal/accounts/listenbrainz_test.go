package accounts

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestListenBrainzKeyMigration(t *testing.T) {
	for _, schema := range []struct {
		name          string
		keys, artwork bool
	}{
		{name: "version seven"},
		{name: "main version eight", keys: true},
		{name: "optimize version eight", artwork: true},
	} {
		t.Run(schema.name, func(t *testing.T) {
			testListenBrainzKeyMigration(t, schema.keys, schema.artwork)
		})
	}
}

func testListenBrainzKeyMigration(t *testing.T, hasKeys, hasArtwork bool) {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "viewer.db")
	root := path + ".accounts"
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", filepath.Join(root, "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	for _, step := range []string{schema, adminSchema, profileSchema, listenBrainzSchema, socialProfileSchema,
		accountDeletionSchema, activityRetentionSchema, ldapSchema} {
		if _, err := old.ExecContext(ctx, step); err != nil {
			t.Fatal(err)
		}
	}
	legacyValue := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	if _, err := old.ExecContext(ctx, `
		INSERT INTO accounts (id, username, salt, password_hash) VALUES ('old', 'listener', zeroblob(16), zeroblob(32));
		INSERT INTO listenbrainz_tokens (account_id, digest) VALUES ('old', ?)`, digest(legacyValue)); err != nil {
		t.Fatal(err)
	}
	var existingKey ListenBrainzKey
	var existingToken string
	if hasKeys {
		if _, err := old.ExecContext(ctx, listenBrainzKeySchema); err != nil {
			t.Fatal(err)
		}
		store := &Store{db: old, root: root}
		existingKey, err = store.CreateListenBrainzKey(ctx, "old", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		existingToken, err = store.RevealListenBrainzKey(ctx, "old", existingKey.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if hasArtwork {
		for _, step := range []string{artworkSchema, "UPDATE server_settings SET online_artwork = 1", "PRAGMA user_version = 8"} {
			if _, err := old.ExecContext(ctx, step); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	settings, err := s.Settings(ctx)
	if err != nil || settings.OnlineArtwork != hasArtwork {
		t.Fatalf("migrated artwork setting: %+v, %v", settings, err)
	}
	if settings.LDAPAccessChecks == nil || !*settings.LDAPAccessChecks {
		t.Fatal("LDAP access checks should be enabled after upgrading")
	}
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 14 {
		t.Fatalf("migrated schema version: %d, %v", version, err)
	}
	if hasKeys {
		if token, err := s.RevealListenBrainzKey(ctx, "old", existingKey.ID); err != nil || token != existingToken {
			t.Fatalf("existing key did not survive the upgrade: %v", err)
		}
	}

	keys, err := s.ListListenBrainzKeys(ctx, "old")
	want := 1
	if hasKeys {
		want++
	}
	if err != nil || len(keys) != want || keys[want-1].Suffix != "" || keys[want-1].CreatedAt != nil {
		t.Fatalf("migrated key metadata: %+v, %v", keys, err)
	}
	if _, err := s.RevealListenBrainzKey(ctx, "old", keys[want-1].ID); !errors.Is(err, ErrLegacyListenBrainzToken) {
		t.Fatalf("migrated key reveal error = %v", err)
	}
	newKey, err := s.CreateListenBrainzKey(ctx, "old", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if profile, err := s.ListenBrainzAccount(ctx, listenBrainzPrefix+legacyValue); err != nil || profile.ID != "old" {
		t.Fatalf("old token no longer authenticates: %+v, %v", profile, err)
	}
	token, err := s.RevealListenBrainzKey(ctx, "old", newKey.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	if err := s.db.QueryRowContext(ctx, "SELECT sealed FROM listenbrainz_tokens WHERE id = ?", newKey.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(token[len(listenBrainzPrefix):])) {
		t.Fatal("stored token contains the secret in plaintext")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if value, err := reopened.RevealListenBrainzKey(ctx, "old", newKey.ID); err != nil || value != token {
		t.Fatalf("new key did not survive the store reopening: %v", err)
	}
}
