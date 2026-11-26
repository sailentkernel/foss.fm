package accounts

import (
	"path/filepath"
	"testing"
	"time"
)

func TestOperationalLogRetentionPreservesAdministrativeEvents(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "viewer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Now()
	if err := db.SaveServerSettings(ctx, "fixture-admin", ServerSettings{RegistrationOpen: false}, now); err != nil {
		t.Fatal(err)
	}
	tx, err := db.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for range logCapacity + 1 {
		if err := recordEvent(ctx, tx, Event{Event: "not_found", Status: 404}, now, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var audit, operational int
	if err := db.db.QueryRowContext(ctx, `
		SELECT count(*) FILTER (WHERE audit = 1 AND event = 'server_settings_changed'),
		       count(*) FILTER (WHERE audit = 0)
		FROM activity_log`).Scan(&audit, &operational); err != nil {
		t.Fatal(err)
	}
	if audit != 1 || operational != logCapacity {
		t.Fatalf("retained %d administrative and %d operational events", audit, operational)
	}
}
