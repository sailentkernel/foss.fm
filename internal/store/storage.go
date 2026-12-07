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
	artworkCapacity    = 512 << 20
	historyWALCapacity = 64 << 20
	historyReserve     = 256 << 20
)

var (
	ErrStorageLimit = errors.New("history or artwork storage limit reached")
	ErrStoreBusy    = errors.New("SQLite is busy")
)

func StorageFailure(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrStorageLimit):
		return "storage_limit"
	case errors.Is(err, ErrStoreBusy):
		return "store_busy"
	}
	var dbError *sqlite.Error
	if errors.As(err, &dbError) {
		switch dbError.Code() & 0xff {
		case sqlite3.SQLITE_FULL:
			return "storage_limit"
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return "store_busy"
		}
	}
	return "store_unavailable"
}

func storageError(err error) error {
	switch StorageFailure(err) {
	case "storage_limit":
		return ErrStorageLimit
	case "store_busy":
		return ErrStoreBusy
	default:
		return err
	}
}

func (s *Store) prepareWrite(ctx context.Context, conn *sql.Conn, imageBytes int64) error {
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
	var pageSize, pageCount, limit, downloadedBytes uint64
	if err := conn.QueryRowContext(ctx, `
		SELECT (SELECT page_size FROM pragma_page_size), (SELECT page_count FROM pragma_page_count),
			(SELECT downloaded_bytes FROM artwork_usage WHERE id = 1)
	`).Scan(&pageSize, &pageCount, &downloadedBytes); err != nil {
		return err
	}
	// Budget each new page twice for the database and its WAL frame.
	growth := (available - historyReserve) / (2 * (pageSize + 32))
	artworkBytes := downloadedBytes + uint64(imageBytes)
	if imageBytes > 0 && artworkBytes > artworkCapacity {
		return ErrStorageLimit
	}
	// Downloaded covers have their own bounded allowance. Local uploads
	// continue to use the normal history quota and disk reserve.
	artworkPages := uint64(0)
	if artworkBytes != 0 {
		// SQLite stores large blobs on overflow pages with their own headers.
		artworkPages = (min(artworkBytes, artworkCapacity)+pageSize-1)/pageSize + 1
	}
	maxPages := min(uint64(s.capacity)/pageSize+artworkPages, pageCount+growth)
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
		return ErrStoreBusy
	}
	return nil
}
