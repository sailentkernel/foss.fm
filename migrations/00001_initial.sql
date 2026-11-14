CREATE TABLE listens (
    id TEXT PRIMARY KEY NOT NULL,
    played_at_epoch INTEGER NOT NULL,
    title TEXT NOT NULL,
    artists_json TEXT NOT NULL,
    album TEXT,
    duration_seconds INTEGER CHECK (duration_seconds >= 0)
) STRICT;

CREATE INDEX listens_played_at_id ON listens (played_at_epoch DESC, id DESC);

CREATE TABLE listen_artists (
    listen_id TEXT NOT NULL REFERENCES listens(id) ON DELETE CASCADE,
    artist TEXT NOT NULL,
    PRIMARY KEY (listen_id, artist)
) STRICT, WITHOUT ROWID;

CREATE TABLE sync_checkpoint (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    source_url TEXT NOT NULL,
    source_timezone TEXT NOT NULL,
    import_start_at INTEGER NOT NULL,
    covered_from INTEGER,
    covered_to INTEGER,
    pending_kind TEXT CHECK (pending_kind IN ('initial', 'poll', 'backfill', 'rescan')),
    pending_from TEXT,
    pending_until TEXT,
    pending_start INTEGER,
    pending_end INTEGER,
    last_attempt_at INTEGER,
    last_success_at INTEGER,
    last_error TEXT,
    CHECK ((covered_from IS NULL) = (covered_to IS NULL)),
    CHECK (covered_from >= import_start_at AND covered_from < covered_to),
    CHECK ((pending_kind IS NULL) = (pending_from IS NULL)
       AND (pending_kind IS NULL) = (pending_until IS NULL)
       AND (pending_kind IS NULL) = (pending_start IS NULL)
       AND (pending_kind IS NULL) = (pending_end IS NULL)),
    CHECK (pending_start >= import_start_at AND pending_start < pending_end)
) STRICT;
