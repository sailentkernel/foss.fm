CREATE TABLE listenbrainz_keys (
    id TEXT PRIMARY KEY NOT NULL,
    account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    digest BLOB NOT NULL UNIQUE CHECK (length(digest) = 32),
    created_at INTEGER,
    suffix TEXT,
    sealed BLOB
) STRICT;

INSERT INTO listenbrainz_keys (id, account_id, digest)
SELECT lower(hex(randomblob(16))), account_id, digest FROM listenbrainz_tokens;

DROP TABLE listenbrainz_tokens;
ALTER TABLE listenbrainz_keys RENAME TO listenbrainz_tokens;
CREATE INDEX listenbrainz_tokens_account ON listenbrainz_tokens (account_id, created_at);

PRAGMA user_version = 8;
