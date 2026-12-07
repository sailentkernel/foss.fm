ALTER TABLE server_settings ADD COLUMN artwork_paused INTEGER NOT NULL DEFAULT 0 CHECK (artwork_paused IN (0, 1));
ALTER TABLE schedules ADD COLUMN art_wait_until INTEGER NOT NULL DEFAULT 0;

-- Rerank unfinished scans after the history database adds artwork priorities.
UPDATE schedules SET art_scan = 1, art_due = 0
WHERE art_scan_id > 0 AND art_scan_id = (SELECT artwork_scan_id FROM server_settings WHERE id = 1)
  AND (art_progress->>'$.pending' > 0 OR art_progress->>'$.retrying' > 0);
