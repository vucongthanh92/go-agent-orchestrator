BEGIN;
ALTER TABLE github_project_bindings DROP COLUMN read_installation_id;
COMMIT;
