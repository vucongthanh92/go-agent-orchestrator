BEGIN;
ALTER TABLE organizations ADD COLUMN archived_at timestamptz, ADD COLUMN lifecycle_version bigint NOT NULL DEFAULT 0 CHECK(lifecycle_version>=0);
ALTER TABLE projects ADD COLUMN archived_at timestamptz, ADD COLUMN lifecycle_version bigint NOT NULL DEFAULT 0 CHECK(lifecycle_version>=0), ADD COLUMN archive_enabled boolean;
ALTER TABLE projects ADD CONSTRAINT archived_project_disabled CHECK(archived_at IS NULL OR NOT enabled), ADD CONSTRAINT archive_previous_state CHECK((archived_at IS NULL)=(archive_enabled IS NULL));
CREATE TABLE workspace_lifecycle_changes (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), actor_id uuid NOT NULL REFERENCES users(id),
 request_key text NOT NULL CHECK(length(request_key) BETWEEN 1 AND 128), request_digest text NOT NULL,
 resource_kind text NOT NULL CHECK(resource_kind IN('organization','project')), resource_id uuid NOT NULL,
 organization_id uuid NOT NULL REFERENCES organizations(id), project_id uuid,
 action text NOT NULL CHECK(action IN('archive','restore')), confirmed_name text NOT NULL,
 lifecycle_version bigint NOT NULL CHECK(lifecycle_version>0), archived_at timestamptz,
 changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(actor_id,request_key), UNIQUE(resource_kind,resource_id,lifecycle_version),
 FOREIGN KEY(organization_id,project_id) REFERENCES projects(org_id,id),
 CHECK((resource_kind='organization' AND resource_id=organization_id AND project_id IS NULL) OR (resource_kind='project' AND resource_id=project_id AND project_id IS NOT NULL)),
 CHECK((action='archive')=(archived_at IS NOT NULL))
);
CREATE FUNCTION workspace_archive_blockers(p uuid) RETURNS TABLE(code text, count bigint) LANGUAGE sql VOLATILE AS $$
 SELECT 'unfinished_runs',count(*) FROM runs WHERE project_id=p AND state NOT IN('MERGED','CANCELLED','FAILED') HAVING count(*)>0
 UNION ALL SELECT 'unconfirmed_stop',count(*) FROM runs r WHERE project_id=p AND
 (worker_id IS NOT NULL OR lease_until IS NOT NULL OR stop_reason='TERMINATION_UNCONFIRMED'
  OR EXISTS(SELECT 1 FROM live_operations l WHERE l.run_id=r.id AND (l.status IN('STARTED','QUARANTINED') OR l.ended_at IS NULL))
  OR EXISTS(SELECT 1 FROM steps s WHERE s.run_id=r.id AND s.started_at IS NOT NULL AND s.ended_at IS NULL)) HAVING count(*)>0
 UNION ALL SELECT 'pending_publication',count(*) FROM publication_operations o JOIN runs r ON r.id=o.run_id WHERE r.project_id=p AND (r.state<>'MERGED' OR COALESCE(o.pr_url,'')='') HAVING count(*)>0
 UNION ALL SELECT 'unsettled_quota',count(*) FROM quota_reservations q WHERE q.project_id=p AND q.settled_at IS NULL HAVING count(*)>0
 UNION ALL SELECT 'reserved_quota',count(*) FROM quota_accounts q WHERE q.project_id=p AND q.reserved_units>0 HAVING count(*)>0
$$;
-- Child writes take the same project lock as archive. This also covers development
-- intake and SQL queue operations that do not pass through the owner browser API.
CREATE FUNCTION workspace_require_active_project(p uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE archived timestamptz;
BEGIN
 SELECT archived_at INTO archived FROM projects WHERE id=p FOR SHARE;
 IF NOT FOUND OR archived IS NOT NULL THEN RAISE EXCEPTION 'project archived or unavailable' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
END $$;
CREATE FUNCTION workspace_guard_child_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p uuid; running boolean; archived timestamptz;
BEGIN
 -- Existing active work already prevents archive. Do not reverse the existing
 -- run->project or quota->project lock order during heartbeat/settlement.
 IF TG_TABLE_NAME='runs' AND TG_OP='UPDATE' THEN
  IF OLD.state NOT IN('MERGED','CANCELLED','FAILED') OR OLD.worker_id IS NOT NULL OR OLD.lease_until IS NOT NULL THEN
   SELECT archived_at INTO archived FROM projects WHERE id=NEW.project_id;
   IF archived IS NOT NULL THEN RAISE EXCEPTION 'project archived' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
   RETURN NEW;
  END IF;
 END IF;
 IF TG_TABLE_NAME IN('live_operations','publication_operations') THEN
  SELECT project_id,(state NOT IN('MERGED','CANCELLED','FAILED') OR worker_id IS NOT NULL) INTO p,running FROM runs WHERE id=NEW.run_id;
  IF running THEN
   SELECT archived_at INTO archived FROM projects WHERE id=p;
   IF archived IS NOT NULL THEN RAISE EXCEPTION 'project archived' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
   RETURN NEW;
  END IF;
 END IF;
 IF TG_TABLE_NAME IN('tasks','runs','incoming_sources','quota_accounts','quota_reservations') THEN p:=NEW.project_id;
 ELSIF TG_TABLE_NAME IN('live_operations','publication_operations') THEN SELECT project_id INTO p FROM runs WHERE id=NEW.run_id;
 END IF;
 PERFORM workspace_require_active_project(p);
 RETURN NEW;
END $$;
CREATE TRIGGER workspace_tasks_guard BEFORE INSERT OR UPDATE ON tasks FOR EACH ROW EXECUTE FUNCTION workspace_guard_child_write();
CREATE TRIGGER workspace_runs_guard BEFORE INSERT OR UPDATE ON runs FOR EACH ROW EXECUTE FUNCTION workspace_guard_child_write();
CREATE TRIGGER workspace_runtime_guard BEFORE INSERT OR UPDATE ON live_operations FOR EACH ROW EXECUTE FUNCTION workspace_guard_child_write();
CREATE TRIGGER workspace_publish_guard BEFORE INSERT OR UPDATE ON publication_operations FOR EACH ROW EXECUTE FUNCTION workspace_guard_child_write();
CREATE TRIGGER workspace_source_guard BEFORE INSERT OR UPDATE ON incoming_sources FOR EACH ROW EXECUTE FUNCTION workspace_guard_child_write();
CREATE TRIGGER workspace_reservation_guard BEFORE INSERT ON quota_reservations FOR EACH ROW EXECUTE FUNCTION workspace_guard_child_write();
CREATE FUNCTION workspace_guard_project() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE parent_archived timestamptz;
BEGIN
 SELECT archived_at INTO parent_archived FROM organizations WHERE id=NEW.org_id FOR SHARE;
 IF parent_archived IS NOT NULL THEN RAISE EXCEPTION 'parent organization archived' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
 IF TG_OP='UPDATE' THEN
  IF OLD.archived_at IS NOT NULL AND NEW.archived_at IS NOT NULL THEN RAISE EXCEPTION 'project archived' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
  IF OLD.archived_at IS NULL AND NEW.archived_at IS NOT NULL THEN
   IF EXISTS(SELECT 1 FROM workspace_archive_blockers(OLD.id)) THEN RAISE EXCEPTION 'archive blockers remain' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
   NEW.archive_enabled:=OLD.enabled; NEW.enabled:=false;
   UPDATE incoming_sources SET enabled=false WHERE project_id=OLD.id AND enabled;
   UPDATE owner_ui_sessions SET active_project_id=NULL WHERE active_project_id=OLD.id;
   UPDATE local_ui_sessions SET revoked_at=clock_timestamp() WHERE project_id=OLD.id AND revoked_at IS NULL;
   UPDATE local_ui_pairings SET used_at=clock_timestamp() WHERE project_id=OLD.id AND used_at IS NULL;
  ELSIF OLD.archived_at IS NOT NULL AND NEW.archived_at IS NULL THEN
   NEW.enabled:=COALESCE(OLD.archive_enabled,false) AND OLD.repo_provider<>'pending'; NEW.archive_enabled:=NULL;
  END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workspace_project_guard BEFORE INSERT OR UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION workspace_guard_project();
CREATE FUNCTION workspace_guard_organization() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.archived_at IS NOT NULL AND NEW.archived_at IS NOT NULL THEN RAISE EXCEPTION 'organization archived' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
 IF OLD.archived_at IS NULL AND NEW.archived_at IS NOT NULL THEN
  PERFORM 1 FROM projects WHERE org_id=OLD.id ORDER BY id FOR UPDATE;
  IF EXISTS(SELECT 1 FROM projects WHERE org_id=OLD.id AND archived_at IS NULL) THEN RAISE EXCEPTION 'archive child projects first' USING ERRCODE='23514',CONSTRAINT='workspace_lifecycle_guard'; END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER workspace_organization_guard BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION workspace_guard_organization();
COMMIT;
