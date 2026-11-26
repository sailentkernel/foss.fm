ALTER TABLE activity_log ADD COLUMN audit INTEGER NOT NULL DEFAULT 0;
UPDATE activity_log SET audit = 1
WHERE event IN ('account_banned', 'account_unbanned', 'server_settings_changed')
   OR (event = 'account_deleted' AND actor <> detail);
CREATE INDEX activity_log_retention ON activity_log(audit, id);

PRAGMA user_version = 6;
