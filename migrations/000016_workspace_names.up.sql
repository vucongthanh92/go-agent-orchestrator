BEGIN;
ALTER TABLE organizations ADD COLUMN name_version bigint NOT NULL DEFAULT 0 CHECK(name_version>=0);
ALTER TABLE projects ADD COLUMN name_version bigint NOT NULL DEFAULT 0 CHECK(name_version>=0);
-- Each accepted request is both its immutable replay receipt and its audit event.
CREATE TABLE workspace_name_changes (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 actor_id uuid NOT NULL REFERENCES users(id),
 request_key text NOT NULL CHECK(length(request_key) BETWEEN 1 AND 128),
 request_digest text NOT NULL,
 resource_kind text NOT NULL CHECK(resource_kind IN ('organization','project')),
 resource_id uuid NOT NULL,
 organization_id uuid NOT NULL REFERENCES organizations(id),
 project_id uuid,
 before_name text NOT NULL,
 after_name text NOT NULL CHECK(octet_length(after_name) BETWEEN 1 AND 120),
 name_version bigint NOT NULL CHECK(name_version>0),
 changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(actor_id,request_key),
 UNIQUE(resource_kind,resource_id,name_version),
 FOREIGN KEY(organization_id,project_id) REFERENCES projects(org_id,id),
 CHECK((resource_kind='organization' AND resource_id=organization_id AND project_id IS NULL) OR
       (resource_kind='project' AND resource_id=project_id AND project_id IS NOT NULL))
);
COMMIT;
