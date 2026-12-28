BEGIN;
DROP TABLE workspace_name_changes;
ALTER TABLE projects DROP COLUMN name_version;
ALTER TABLE organizations DROP COLUMN name_version;
COMMIT;
