package accounts

import (
	"database/sql"
	"testing"
)

func TestExistingAccountsStartWithPrivateProfiles(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, migration := range []string{schema, adminSchema, profileSchema, listenBrainzSchema} {
		if _, err := db.ExecContext(ctx, migration); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO accounts(id, username, salt, password_hash, bio)
		VALUES ('fixture-id', 'fixture-listener', x'01', x'02', 'Synthetic bio')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := &Store{db: db}
	visibility, err := store.ProfileVisibility(ctx, "fixture-id")
	if err != nil || visibility.Public || visibility.Sections == nil || len(visibility.Sections) != 0 {
		t.Fatalf("migrated visibility = %+v, err = %v", visibility, err)
	}
	profile, err := store.Profile(ctx, "fixture-listener")
	if err != nil || profile.Bio != "Synthetic bio" {
		t.Fatalf("migrated profile = %+v, err = %v", profile, err)
	}
}
