ALTER TABLE accounts ADD COLUMN profile_public INTEGER NOT NULL DEFAULT 0 CHECK (profile_public IN (0, 1));
ALTER TABLE accounts ADD COLUMN profile_sections TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(profile_sections) AND json_type(profile_sections) = 'array');

CREATE INDEX public_accounts_by_username ON accounts(username) WHERE profile_public = 1 AND banned = 0;

CREATE TABLE profile_follows (
    follower_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    followed_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    PRIMARY KEY (follower_id, followed_id),
    CHECK (follower_id <> followed_id)
) WITHOUT ROWID;
CREATE INDEX profile_follows_by_target ON profile_follows(followed_id, follower_id);

PRAGMA user_version = 4;
