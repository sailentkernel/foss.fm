package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	historyCapacity    = 512 << 20
	historyWALCapacity = 64 << 20
	historyReserve     = 256 << 20
)

var ErrStorageLimit = errors.New("history storage limit reached")

func storageError(err error) error {
	var dbError *sqlite.Error
	if errors.As(err, &dbError) && dbError.Code()&0xff == sqlite3.SQLITE_FULL {
		return ErrStorageLimit
	}
	return err
}

func (s *Store) prepareWrite(ctx context.Context, conn *sql.Conn) error {
	available, err := availableHistorySpace(s.path)
	if err != nil {
		return err
	}
	if available < historyReserve {
		return ErrStorageLimit
	}
	if wal, err := os.Stat(s.path + "-wal"); err == nil && wal.Size() >= historyWALCapacity {
		// A reader can pin the WAL. Refuse further growth if it cannot be reset.
		if err := truncateWAL(ctx, conn); err != nil {
			return err
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var pageSize, pageCount, limit uint64
	if err := conn.QueryRowContext(ctx, `
		SELECT (SELECT page_size FROM pragma_page_size), (SELECT page_count FROM pragma_page_count)
	`).Scan(&pageSize, &pageCount); err != nil {
		return err
	}
	// Budget each new page twice for the database and its WAL frame.
	growth := (available - historyReserve) / (2 * (pageSize + 32))
	maxPages := min(uint64(s.capacity)/pageSize, pageCount+growth)
	// SQLite clamps the limit to the current page count for large existing
	// histories. Those histories can still use their already allocated pages.
	return conn.QueryRowContext(ctx, fmt.Sprintf("PRAGMA max_page_count = %d", max(1, maxPages))).Scan(&limit)
}

func truncateWAL(ctx context.Context, conn *sql.Conn) error {
	var busy, frames, checkpointed int
	if err := conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return ErrStorageLimit
	}
	return nil
}
