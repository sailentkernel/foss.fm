ALTER TABLE artwork ADD COLUMN scan_id INTEGER NOT NULL DEFAULT 0;
CREATE INDEX artwork_scan_state ON artwork (scan_id, state, mode) WHERE scan_id > 0;

CREATE TABLE artwork_usage (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    downloaded_bytes INTEGER NOT NULL CHECK (downloaded_bytes >= 0)
) STRICT;

INSERT INTO artwork_usage
SELECT 1, coalesce(sum(length(image)), 0) FROM artwork WHERE mode = 'auto';

CREATE TRIGGER artwork_usage_insert AFTER INSERT ON artwork
WHEN new.mode = 'auto' AND new.image IS NOT NULL BEGIN
    UPDATE artwork_usage SET downloaded_bytes = downloaded_bytes + length(new.image) WHERE id = 1;
END;

CREATE TRIGGER artwork_usage_update AFTER UPDATE OF mode, image ON artwork
WHEN old.image IS NOT NULL OR new.image IS NOT NULL BEGIN
    UPDATE artwork_usage SET downloaded_bytes = downloaded_bytes
        - CASE WHEN old.mode = 'auto' THEN coalesce(length(old.image), 0) ELSE 0 END
        + CASE WHEN new.mode = 'auto' THEN coalesce(length(new.image), 0) ELSE 0 END
    WHERE id = 1;
END;

CREATE TRIGGER artwork_usage_delete AFTER DELETE ON artwork
WHEN old.mode = 'auto' AND old.image IS NOT NULL BEGIN
    UPDATE artwork_usage SET downloaded_bytes = downloaded_bytes - length(old.image) WHERE id = 1;
END;
