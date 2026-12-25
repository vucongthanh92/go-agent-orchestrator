BEGIN;
CREATE TABLE membership_revocations(
    project_id uuid NOT NULL,
    user_id uuid NOT NULL,
    revoked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY(project_id,user_id),
    FOREIGN KEY(project_id,user_id) REFERENCES project_members(project_id,user_id)
);
COMMIT;
