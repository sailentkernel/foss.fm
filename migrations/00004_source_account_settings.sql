ALTER TABLE source_settings ADD COLUMN sync_interval_seconds INTEGER;
ALTER TABLE source_settings ADD COLUMN basic_username TEXT NOT NULL DEFAULT '';
ALTER TABLE source_settings ADD COLUMN basic_password TEXT NOT NULL DEFAULT '';
