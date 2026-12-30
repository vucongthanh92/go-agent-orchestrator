BEGIN;
CREATE TABLE github_publish_grants (
 project_id uuid PRIMARY KEY REFERENCES github_project_bindings(project_id),
 installation_id bigint NOT NULL CHECK (installation_id > 0),
 verified_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
COMMIT;
