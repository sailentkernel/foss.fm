package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/sailentkernel/navidrome-viewer/migrations"
	"modernc.org/sqlite"
)

type Store struct {
	db       *sql.DB
	path     string
	capacity int
	writeMu  sync.Mutex
	sharedMu sync.Mutex
	shared   sharedSummary
}

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("viewer_lower", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if args[0] == nil {
				return nil, nil
			}
			// Passing bytes preserves embedded NUL characters through SQLite's
			// function binding and keeps instr byte-exact after lowercasing.
			return []byte(strings.ToLower(string(args[0].([]byte)))), nil
		})
	sqlite.MustRegisterCollationUtf8("viewer_artist_order", func(a, b string) int {
		var left, right []string
		// Both values were encoded from canonical artist arrays by the store.
		if json.Unmarshal([]byte(a), &left) != nil || json.Unmarshal([]byte(b), &right) != nil {
			return strings.Compare(a, b)
		}
		return slices.Compare(left, right)
	})
}

func Open(ctx context.Context, path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	params := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)", "journal_mode(WAL)"}}
	dsn := url.URL{Scheme: "file", Path: absolute, RawQuery: params.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate SQLite: %w", err)
	}
	return &Store{db: db, path: absolute, capacity: historyCapacity}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		return err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var version int
	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(files) {
		return fmt.Errorf("unsupported SQLite schema version %d", version)
	}
	hasCredentials := version >= 4 && version < 7
	if hasCredentials {
		// Eliminate unused pages before the secure-delete migration rewrites
		// live rows that still contain the retired credentials.
		if _, err := conn.ExecContext(ctx, "VACUUM"); err != nil {
			return err
		}
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version == 9 {
		// optimize2 originally shipped the rollup schema as version 9. Main
		// shipped deleted listens as version 9, so these databases need the
		// deletion migration and can skip recreating the existing rollups.
		var hasRollups, hasDeletedListens bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'listen_rollups'),
				EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'deleted_listens')
		`).Scan(&hasRollups, &hasDeletedListens); err != nil {
			return err
		}
		if hasRollups {
			if !hasDeletedListens {
				if err := applyMigration(ctx, tx, "00009_deleted_listens.sql"); err != nil {
					return err
				}
			}
			version = 10
			if _, err := tx.ExecContext(ctx, "PRAGMA user_version = 10"); err != nil {
				return err
			}
		}
	}
	for i, name := range files[version:] {
		next := version + i + 1
		if !strings.HasPrefix(name, fmt.Sprintf("%05d_", next)) {
			return fmt.Errorf("unexpected migration filename %s", name)
		}
		if err := applyMigration(ctx, tx, name); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", next)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if hasCredentials {
		return truncateWAL(ctx, conn)
	}
	return nil
}

func applyMigration(ctx context.Context, tx *sql.Tx, name string) error {
	body, err := migrations.Files.ReadFile(name)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, string(body)); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) CheckReady(ctx context.Context) error {
	return s.db.QueryRowContext(ctx, "SELECT (SELECT played_at_epoch FROM listens LIMIT 1)").
		Scan(new(sql.NullInt64))
}

func (s *Store) read(ctx context.Context, query func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	return runTransaction(tx, err, query)
}

func (s *Store) write(ctx context.Context, query func(*sql.Tx) error) error {
	return s.writeWithArtwork(ctx, 0, query)
}

func (s *Store) writeWithArtwork(ctx context.Context, imageBytes int64, query func(*sql.Tx) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := s.prepareWrite(ctx, conn, imageBytes); err != nil {
		return storageError(err)
	}
	tx, err := conn.BeginTx(ctx, nil)
	return storageError(runTransaction(tx, err, query))
}

func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
}

func runTransaction(tx *sql.Tx, err error, query func(*sql.Tx) error) error {
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := query(tx); err != nil {
		return err
	}
	return tx.Commit()
}
