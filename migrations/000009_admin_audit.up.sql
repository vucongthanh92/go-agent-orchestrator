BEGIN;
CREATE TABLE team_audit_events(
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    event_type text NOT NULL,
    subject_id uuid,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX team_audit_project_idx ON team_audit_events(project_id,created_at);
COMMIT;
