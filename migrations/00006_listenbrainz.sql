ALTER TABLE listens ADD COLUMN duration_played_ms INTEGER CHECK (duration_played_ms >= 0);
ALTER TABLE listens ADD COLUMN track_length_ms INTEGER CHECK (track_length_ms > 0);
ALTER TABLE listens ADD COLUMN listenbrainz_metadata TEXT CHECK (json_valid(listenbrainz_metadata));

CREATE TABLE playing_now (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    track_metadata TEXT NOT NULL CHECK (json_valid(track_metadata)),
    expires_at INTEGER NOT NULL
) STRICT;

CREATE TABLE migrated_histories (
    filename TEXT PRIMARY KEY
) STRICT;

CREATE TABLE local_history_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    timezone TEXT NOT NULL,
    online_artwork INTEGER NOT NULL CHECK (online_artwork IN (0, 1))
) STRICT;
