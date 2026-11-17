ALTER TABLE accounts ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0;
ALTER TABLE accounts ADD COLUMN banned INTEGER NOT NULL DEFAULT 0;

CREATE TABLE server_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    registration_open INTEGER NOT NULL DEFAULT 1,
    background_paused INTEGER NOT NULL DEFAULT 0
);
INSERT INTO server_settings (id) VALUES (1);

CREATE TABLE activity_log (
    id INTEGER PRIMARY KEY,
    created_at INTEGER NOT NULL,
    event TEXT NOT NULL,
    actor TEXT NOT NULL,
    detail TEXT NOT NULL,
    status INTEGER NOT NULL
);

PRAGMA user_version = 1;
