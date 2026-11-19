CREATE TABLE listenbrainz_tokens (
    account_id TEXT PRIMARY KEY NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    digest BLOB NOT NULL UNIQUE CHECK (length(digest) = 32)
) STRICT;

PRAGMA user_version = 3;
