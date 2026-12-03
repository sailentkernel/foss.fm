ALTER TABLE server_settings ADD COLUMN online_artwork INTEGER NOT NULL DEFAULT 0 CHECK (online_artwork IN (0, 1));
PRAGMA user_version = 8;
