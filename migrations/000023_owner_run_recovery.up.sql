BEGIN;
ALTER TABLE runs
    ADD COLUMN recovery_parent_id uuid UNIQUE REFERENCES runs(id),
    ADD COLUMN recovery_intake jsonb,
    ADD COLUMN recovery_stop_confirmed_at timestamptz,
    ADD CHECK ((recovery_parent_id IS NULL) = (recovery_intake IS NULL));
COMMIT;
