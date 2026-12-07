-- Keep one lifetime summary per distinct recording and album credit combination.
-- Date-filtered reads use the original events when a range cuts into the history.
CREATE TABLE listen_rollups (
    title TEXT NOT NULL,
    artists_json TEXT NOT NULL,
    album TEXT,
    album_artists_json TEXT NOT NULL,
    release_mbid TEXT NOT NULL,
    plays INTEGER NOT NULL,
    first_at INTEGER NOT NULL,
    recent INTEGER NOT NULL,
    latest TEXT NOT NULL,
    min_id TEXT NOT NULL,
    max_id TEXT NOT NULL,
    known INTEGER NOT NULL,
    estimated INTEGER NOT NULL,
    seconds REAL NOT NULL,
    known_seconds INTEGER NOT NULL,
    known_ms INTEGER NOT NULL,
    estimated_seconds INTEGER NOT NULL,
    estimated_ms INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX listen_rollups_recording ON listen_rollups
    (title, artists_json, coalesce(album, ''), album IS NOT NULL, album_artists_json, release_mbid);

CREATE VIEW listen_rollup_events AS
    SELECT title, artists_json, album, album_artists_json, release_mbid,
        1 AS plays, played_at_epoch AS first_at, played_at_epoch AS recent,
        -- Fixed-width epoch prefix preserves chronological order, including pre-1970 plays.
        printf('%012d', played_at_epoch + 62135596800) || id AS latest,
        id AS min_id, id AS max_id,
        (duration_played_ms IS NOT NULL OR duration_seconds IS NOT NULL) AS known,
        (duration_played_ms IS NULL AND duration_seconds IS NULL
            AND (track_length_ms IS NOT NULL OR track_length_seconds IS NOT NULL)) AS estimated,
        coalesce((duration_played_ms + 500) / 1000, duration_seconds,
            max(1, (track_length_ms + 500) / 1000), track_length_seconds, 0) AS seconds,
        coalesce(duration_played_ms / 1000, duration_seconds, 0) AS known_seconds,
        coalesce(duration_played_ms % 1000, 0) AS known_ms,
        CASE WHEN duration_played_ms IS NULL AND duration_seconds IS NULL
            THEN coalesce(track_length_ms / 1000, track_length_seconds, 0) ELSE 0 END AS estimated_seconds,
        CASE WHEN duration_played_ms IS NULL AND duration_seconds IS NULL
            THEN coalesce(track_length_ms % 1000, 0) ELSE 0 END AS estimated_ms
    FROM listens;

CREATE VIEW listen_rollup_totals AS
    SELECT title, artists_json, album, album_artists_json, release_mbid,
        count(*), min(first_at), max(recent), max(latest), min(min_id), max(max_id),
        sum(known), sum(estimated), total(seconds),
        cast(sum(known_seconds >> 32) * 4294967296 + sum(known_seconds & 4294967295) AS INTEGER), sum(known_ms),
        cast(sum(estimated_seconds >> 32) * 4294967296 + sum(estimated_seconds & 4294967295) AS INTEGER), sum(estimated_ms)
    FROM listen_rollup_events
    GROUP BY title, artists_json, album, album_artists_json, release_mbid;

CREATE TABLE listen_rollup_dirty (id INTEGER PRIMARY KEY CHECK (id = 1)) STRICT;

INSERT INTO listen_rollups SELECT * FROM listen_rollup_totals;

CREATE TRIGGER listens_rollup_insert AFTER INSERT ON listens BEGIN
    INSERT INTO listen_rollups SELECT * FROM listen_rollup_events
        WHERE max_id = new.id AND NOT EXISTS (SELECT 1 FROM listen_rollup_dirty)
    ON CONFLICT DO UPDATE SET
        plays = plays + 1, first_at = min(first_at, excluded.first_at),
        recent = max(recent, excluded.recent), latest = max(latest, excluded.latest),
        min_id = min(min_id, excluded.min_id), max_id = max(max_id, excluded.max_id),
        known = known + excluded.known, estimated = estimated + excluded.estimated,
        seconds = seconds + excluded.seconds,
        known_seconds = cast(known_seconds + excluded.known_seconds AS INTEGER),
        known_ms = known_ms + excluded.known_ms,
        estimated_seconds = cast(estimated_seconds + excluded.estimated_seconds AS INTEGER),
        estimated_ms = estimated_ms + excluded.estimated_ms;
END;

-- Legacy rescans can replace a window. The store rebuilds after the batch before committing.
CREATE TRIGGER listens_rollup_delete AFTER DELETE ON listens BEGIN
    INSERT OR IGNORE INTO listen_rollup_dirty VALUES (1);
END;

CREATE TRIGGER listens_rollup_update AFTER UPDATE ON listens BEGIN
    INSERT OR IGNORE INTO listen_rollup_dirty VALUES (1);
END;

ALTER TABLE listen_artists ADD COLUMN artist_played_at INTEGER NOT NULL DEFAULT 0;
UPDATE listen_artists SET artist_played_at = (SELECT played_at_epoch FROM listens WHERE id = listen_id);
DROP INDEX listen_artists_name;
CREATE INDEX listen_artists_name_time ON listen_artists (artist, artist_played_at DESC, listen_id DESC);

CREATE TRIGGER listens_artist_time_update AFTER UPDATE OF played_at_epoch ON listens BEGIN
    UPDATE listen_artists SET artist_played_at = new.played_at_epoch WHERE listen_id = new.id;
END;
