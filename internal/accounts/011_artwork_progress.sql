ALTER TABLE server_settings ADD COLUMN artwork_scan_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE schedules ADD COLUMN art_scan_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE schedules ADD COLUMN art_progress TEXT NOT NULL DEFAULT '{}';
ALTER TABLE schedules ADD COLUMN art_error TEXT NOT NULL DEFAULT '';

UPDATE server_settings SET artwork_scan_id = 1 WHERE EXISTS (SELECT 1 FROM schedules WHERE art_scan = 1);
UPDATE schedules SET art_scan_id = 1 WHERE art_scan = 1;
