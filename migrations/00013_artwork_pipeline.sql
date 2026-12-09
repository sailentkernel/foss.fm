ALTER TABLE artwork ADD COLUMN wikidata_id TEXT NOT NULL DEFAULT '';
ALTER TABLE artwork ADD COLUMN release_group_id TEXT NOT NULL DEFAULT '';
ALTER TABLE artwork ADD COLUMN release_artist_id TEXT NOT NULL DEFAULT '';
ALTER TABLE artwork ADD COLUMN provider_issue TEXT NOT NULL DEFAULT '';

-- Old unresolved automatic entries can use the new providers immediately.
UPDATE artwork SET state = 'pending', next_attempt = 0, failures = 0
WHERE mode = 'auto' AND image IS NULL AND eligible = 1 AND pinned_mbid = '';

-- Existing photos have no fetch timestamp. Serve them while they refresh.
UPDATE artwork SET next_attempt = 0
WHERE mode = 'auto' AND kind = 'artist' AND image IS NOT NULL;
