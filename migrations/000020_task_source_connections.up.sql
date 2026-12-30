BEGIN;
CREATE TABLE task_source_connections (
 project_id uuid REFERENCES github_project_bindings(project_id),
 provider text CHECK (provider IN ('github', 'jira')),
 cloud_id text NOT NULL,
 external_id bigint NOT NULL CHECK (external_id > 0),
 available boolean NOT NULL,
 checked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
 PRIMARY KEY (project_id, provider),
 CHECK ((provider = 'github' AND cloud_id = '') OR (provider = 'jira' AND cloud_id <> ''))
);
COMMIT;
