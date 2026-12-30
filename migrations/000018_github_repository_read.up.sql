BEGIN;
ALTER TABLE github_project_bindings
ADD COLUMN read_installation_id bigint NOT NULL DEFAULT 0 CHECK (read_installation_id >= 0);
COMMIT;
