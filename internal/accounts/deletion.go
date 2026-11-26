package accounts

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// DeleteAccount revokes access and queues filesystem cleanup in the same transaction.
// A self-deletion is bound to the signed-in account ID, even if its name is reused.
func (s *Store) DeleteAccount(ctx context.Context, actor, name, selfID string, now time.Time) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var id string
	var admin bool
	err = tx.QueryRowContext(ctx, `
		SELECT id, is_admin FROM accounts WHERE username = ? AND (? = '' OR id = ?) AND (? = '' OR banned = 0)`,
		name, selfID, selfID, selfID).Scan(&id, &admin)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrNoAccount
	case err != nil:
		return "", err
	case admin && selfID == "":
		return "", ErrProtectedAdmin
	}
	if admin {
		if _, err := tx.ExecContext(ctx, "UPDATE server_settings SET deleted_admin_username = ? WHERE id = 1", name); err != nil {
			return "", err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO account_history_deletions VALUES (?)", id); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM accounts WHERE id = ?", id); err != nil {
		return "", err
	}
	if err := recordEvent(ctx, tx, Event{Event: "account_deleted", Actor: actor, Detail: name}, now, selfID == "" || admin); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func (s *Store) PendingHistoryDeletions(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT account_id FROM account_history_deletions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) RemoveDeletedHistory(ctx context.Context, id string) error {
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 16 {
		return errors.New("invalid account ID for history deletion")
	}
	if err := os.RemoveAll(filepath.Dir(s.HistoryPath(id))); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM account_history_deletions WHERE account_id = ?", id)
	return err
}
