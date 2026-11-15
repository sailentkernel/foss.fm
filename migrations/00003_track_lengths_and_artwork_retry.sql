ALTER TABLE listens ADD COLUMN track_length_seconds INTEGER CHECK (track_length_seconds > 0);
ALTER TABLE sync_checkpoint ADD COLUMN track_lengths_pending INTEGER NOT NULL DEFAULT 0 CHECK (track_lengths_pending IN (0, 1));
UPDATE sync_checkpoint SET track_lengths_pending = 1;

-- Recheck unsuccessful automatic lookups with the new Maloja artwork source.
UPDATE artwork
SET state = 'pending', next_attempt = 0, failures = 0
WHERE mode = 'auto' AND state IN ('missing', 'retrying')
  AND (eligible = 1 OR pinned_mbid <> '');
