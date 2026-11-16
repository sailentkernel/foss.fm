CREATE TABLE IF NOT EXISTS accounts (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    salt BLOB NOT NULL,
    password_hash BLOB NOT NULL,
    avatar BLOB,
    avatar_type TEXT,
    avatar_version INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS sessions (
    digest BLOB PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_expiration ON sessions(expires_at);
CREATE INDEX IF NOT EXISTS sessions_account_expiration ON sessions(account_id, expires_at DESC);

CREATE TABLE IF NOT EXISTS rate_limits (
    key TEXT NOT NULL,
    window_start INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    attempts INTEGER NOT NULL,
    PRIMARY KEY (key, window_start)
);
CREATE INDEX IF NOT EXISTS rate_limit_expiration ON rate_limits(expires_at);

CREATE TABLE IF NOT EXISTS schedules (
    account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    generation INTEGER NOT NULL DEFAULT 0,
    sync_due INTEGER NOT NULL,
    poll_due INTEGER NOT NULL,
    manual INTEGER NOT NULL DEFAULT 0,
    retry_until INTEGER NOT NULL DEFAULT 0,
    sync_lease INTEGER NOT NULL DEFAULT 0,
    art_due INTEGER,
    art_lease INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS sync_due_order ON schedules(sync_due);
CREATE INDEX IF NOT EXISTS art_due_order ON schedules(art_due) WHERE art_due IS NOT NULL;
