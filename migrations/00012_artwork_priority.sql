ALTER TABLE artwork ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;

CREATE INDEX artwork_priority ON artwork (priority DESC, next_attempt, key)
    WHERE mode = 'auto' AND next_attempt IS NOT NULL;
