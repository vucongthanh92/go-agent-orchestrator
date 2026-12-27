BEGIN;
CREATE TABLE local_ui_pairings (
    digest text PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(id),
    user_id uuid NOT NULL REFERENCES users(id),
    expires_at timestamptz NOT NULL,
    used_at timestamptz
);
CREATE TABLE local_ui_sessions (
    digest text PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(id),
    user_id uuid NOT NULL REFERENCES users(id),
    csrf text NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);
COMMIT;
