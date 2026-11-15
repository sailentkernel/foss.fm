CREATE TABLE active_source (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    source_url TEXT NOT NULL,
    source_timezone TEXT NOT NULL
) STRICT;

CREATE TABLE source_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    import_start_date TEXT,
    online_artwork INTEGER NOT NULL CHECK (online_artwork IN (0, 1)),
    FOREIGN KEY (id) REFERENCES sync_checkpoint (id)
) STRICT;

ALTER TABLE sync_checkpoint ADD COLUMN commit_revision INTEGER NOT NULL DEFAULT 0;
ALTER TABLE listens ADD COLUMN album_artists_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE listens ADD COLUMN release_mbid TEXT NOT NULL DEFAULT '';

-- A later floor can hide retained rows. An earlier floor makes them visible
-- again only after a fresh scan commits that part of the history.
CREATE VIEW covered_listens AS
    SELECT listens.* FROM sync_checkpoint CROSS JOIN listens
    WHERE sync_checkpoint.id = 1
      AND listens.played_at_epoch >= sync_checkpoint.covered_from
      AND listens.played_at_epoch < sync_checkpoint.covered_to;

CREATE TABLE artwork (
    key TEXT PRIMARY KEY NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('album', 'artist')),
    name TEXT NOT NULL,
    credits_json TEXT NOT NULL,
    source_mbid TEXT NOT NULL,
    pinned_mbid TEXT NOT NULL DEFAULT '',
    resolved_mbid TEXT NOT NULL DEFAULT '',
    eligible INTEGER NOT NULL CHECK (eligible IN (0, 1)),
    mode TEXT NOT NULL DEFAULT 'auto' CHECK (mode IN ('auto', 'local', 'hidden')),
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'ready', 'missing', 'retrying')),
    next_attempt INTEGER,
    failures INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL DEFAULT 0,
    image BLOB,
    mime TEXT NOT NULL DEFAULT '',
    credit TEXT NOT NULL DEFAULT '',
    license TEXT NOT NULL DEFAULT '',
    license_url TEXT NOT NULL DEFAULT '',
    source_url TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX artwork_due ON artwork (next_attempt, key)
    WHERE mode = 'auto' AND next_attempt IS NOT NULL;

CREATE INDEX listen_artists_name ON listen_artists (artist);
