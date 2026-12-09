ALTER TABLE schedules DROP COLUMN art_wait_until;

-- Revisit dormant queues and abandoned leases after the history migration.
UPDATE schedules SET art_due = 0, art_lease = 0,
    art_error = CASE WHEN art_error LIKE 'provider %' THEN '' ELSE art_error END;
