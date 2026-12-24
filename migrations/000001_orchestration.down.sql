BEGIN;

DROP TABLE audit_events, checks, artifacts, approvals, steps, runs, tasks,
    policy_versions, projects, users, organizations;

COMMIT;
