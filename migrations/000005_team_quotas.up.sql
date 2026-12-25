BEGIN;
CREATE TABLE project_members (
    project_id uuid NOT NULL REFERENCES projects(id),
    user_id uuid NOT NULL REFERENCES users(id),
    role text NOT NULL CHECK(role IN ('project_lead','developer','viewer')),
    PRIMARY KEY(project_id,user_id)
);
CREATE TABLE api_tokens (
    digest text PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz
);
CREATE TABLE quota_accounts (
    project_id uuid NOT NULL,
    user_id uuid NOT NULL,
    limit_units bigint NOT NULL CHECK(limit_units>=0),
    reserved_units bigint NOT NULL DEFAULT 0 CHECK(reserved_units>=0),
    used_units bigint NOT NULL DEFAULT 0 CHECK(used_units>=0),
    PRIMARY KEY(project_id,user_id),
    FOREIGN KEY(project_id,user_id) REFERENCES project_members(project_id,user_id),
    CHECK(reserved_units+used_units<=limit_units)
);
CREATE TABLE quota_reservations (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL,
    user_id uuid NOT NULL,
    operation_key text NOT NULL,
    units bigint NOT NULL CHECK(units>0),
    actual_units bigint CHECK(actual_units>=0 AND actual_units<=units),
    settled_at timestamptz,
    UNIQUE(project_id,user_id,operation_key),
    FOREIGN KEY(project_id,user_id) REFERENCES quota_accounts(project_id,user_id),
    CHECK((settled_at IS NULL)=(actual_units IS NULL))
);
COMMIT;
