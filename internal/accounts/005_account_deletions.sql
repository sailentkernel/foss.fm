CREATE TABLE account_history_deletions (
    account_id TEXT PRIMARY KEY
) WITHOUT ROWID;

ALTER TABLE server_settings ADD COLUMN deleted_admin_username TEXT NOT NULL DEFAULT '';

PRAGMA user_version = 5;
