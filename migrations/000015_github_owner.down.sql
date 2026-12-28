BEGIN;
DROP TABLE github_project_bindings,onboarding_requests,owner_ui_sessions,owner_github_credentials,github_login_flows,owner_setup_codes,local_installation;
ALTER TABLE projects DROP CONSTRAINT projects_org_identity;
ALTER TABLE projects DROP COLUMN name;
COMMIT;
