BEGIN;
-- Singleton serializes first-owner enrollment without changing legacy identities.
CREATE TABLE local_installation (
 id integer PRIMARY KEY CHECK(id=1),
 owner_id uuid UNIQUE REFERENCES users(id),
 github_id bigint UNIQUE CHECK(github_id>0)
);
INSERT INTO local_installation(id) VALUES(1);
CREATE TABLE owner_setup_codes (
 digest text PRIMARY KEY,
 existing_user_id uuid REFERENCES users(id),
 expires_at timestamptz NOT NULL,
 used_at timestamptz
);
CREATE TABLE github_login_flows (
 digest text PRIMARY KEY,
 browser_digest text NOT NULL,
 verifier bytea NOT NULL,
 setup_digest text REFERENCES owner_setup_codes(digest),
 expires_at timestamptz NOT NULL,
 used_at timestamptz
);
CREATE TABLE owner_github_credentials (
 user_id uuid PRIMARY KEY REFERENCES users(id),
 token bytea NOT NULL,
 expires_at timestamptz
);
CREATE TABLE owner_ui_sessions (
 digest text PRIMARY KEY,
 user_id uuid NOT NULL REFERENCES users(id),
 csrf text NOT NULL,
 active_project_id uuid REFERENCES projects(id),
 expires_at timestamptz NOT NULL,
 revoked_at timestamptz
);
ALTER TABLE projects ADD COLUMN name text NOT NULL DEFAULT '';
CREATE TABLE onboarding_requests (
 user_id uuid NOT NULL REFERENCES users(id),
 request_key text NOT NULL,
 request_digest text NOT NULL,
 resource_id uuid NOT NULL,
 PRIMARY KEY(user_id,request_key)
);
ALTER TABLE projects ADD CONSTRAINT projects_org_identity UNIQUE(org_id,id);
CREATE TABLE github_project_bindings (
 project_id uuid PRIMARY KEY REFERENCES projects(id),
 org_id uuid NOT NULL REFERENCES organizations(id),
 repository_id bigint NOT NULL CHECK(repository_id>0),
 UNIQUE(org_id,repository_id),
 FOREIGN KEY(org_id,project_id) REFERENCES projects(org_id,id)
);
COMMIT;
