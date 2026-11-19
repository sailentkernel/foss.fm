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
	db      *sql.DB
	writeMu sync.Mutex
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
	return &Store{db: db}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	files, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(files) {
		return fmt.Errorf("unsupported SQLite schema version %d", version)
	}
	for i, name := range files[version:] {
		next := version + i + 1
		if !strings.HasPrefix(name, fmt.Sprintf("%05d_", next)) {
			return fmt.Errorf("unexpected migration filename %s", name)
		}
		body, err := migrations.Files.ReadFile(name)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", next)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) CheckReady(ctx context.Context) error {
	return s.db.QueryRowContext(ctx, "SELECT (SELECT played_at_epoch FROM listens LIMIT 1)").
		Scan(new(sql.NullInt64))
}

func (s *Store) read(ctx context.Context, query func(*sql.Tx) error) error {
	return s.transaction(ctx, &sql.TxOptions{ReadOnly: true}, query)
}

func (s *Store) write(ctx context.Context, query func(*sql.Tx) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.transaction(ctx, nil, query)
}

func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}

func (s *Store) transaction(ctx context.Context, options *sql.TxOptions, query func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, options)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := query(tx); err != nil {
		return err
	}
	return tx.Commit()
}
