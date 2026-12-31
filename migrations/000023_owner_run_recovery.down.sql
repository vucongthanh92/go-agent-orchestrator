BEGIN;
ALTER TABLE runs DROP COLUMN recovery_stop_confirmed_at,
    DROP COLUMN recovery_intake, DROP COLUMN recovery_parent_id;
COMMIT;
