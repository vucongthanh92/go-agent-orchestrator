BEGIN;
CREATE TABLE organization_members(
    org_id uuid NOT NULL REFERENCES organizations(id),
    user_id uuid NOT NULL REFERENCES users(id),
    role text NOT NULL CHECK(role IN ('admin','member')),
    PRIMARY KEY(org_id,user_id)
);
CREATE TABLE system_settings(
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES organizations(id),
    revision bigint NOT NULL CHECK(revision>0),
    config_json jsonb NOT NULL,
    digest text NOT NULL,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(org_id,revision)
);
COMMIT;
