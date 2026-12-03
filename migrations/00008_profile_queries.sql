CREATE INDEX listens_track_time ON listens (title, artists_json, played_at_epoch DESC, id DESC);
CREATE INDEX listens_release_time ON listens (release_mbid, played_at_epoch DESC, id DESC)
    WHERE album IS NOT NULL AND release_mbid <> '';
CREATE INDEX listens_album_time ON listens (
    album, CASE WHEN json_array_length(album_artists_json) > 0 THEN album_artists_json ELSE artists_json END,
    played_at_epoch DESC, id DESC
) WHERE release_mbid = '' AND album IS NOT NULL;

-- Retry cached failures with the expanded artwork matching rules.
UPDATE artwork SET next_attempt = 0, failures = 0, state = 'pending'
    WHERE mode = 'auto' AND eligible = 1 AND state IN ('missing', 'retrying');
