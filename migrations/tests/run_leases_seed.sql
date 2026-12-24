INSERT INTO organizations VALUES ('00000000-0000-0000-0000-000000000001', 'test');
INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000002', 'fixture', 'Worker test');
INSERT INTO projects (id, org_id, repo_provider, repo_external_id, canonical_url, target_branch)
VALUES ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000001',
    'fixture', 'repo', 'https://example.invalid/repo', 'main');
INSERT INTO policy_versions (id, project_id, revision, config_json, digest, created_by)
VALUES ('00000000-0000-0000-0000-000000000004', '00000000-0000-0000-0000-000000000003',
    1, '{}', 'fixture', '00000000-0000-0000-0000-000000000002');
INSERT INTO tasks (id, project_id, owner_id, source, request_key, request_digest, source_revision, issue_snapshot_ref)
VALUES ('00000000-0000-0000-0000-000000000005', '00000000-0000-0000-0000-000000000003',
    '00000000-0000-0000-0000-000000000002', 'manual', 'fixture', 'fixture', '1', 'fixture');
INSERT INTO runs (id, task_id, project_id, policy_version_id, base_sha, next_run_at)
SELECT id, '00000000-0000-0000-0000-000000000005', '00000000-0000-0000-0000-000000000003',
    '00000000-0000-0000-0000-000000000004', 'base', queued
FROM (VALUES
    ('00000000-0000-0000-0000-000000000006'::uuid, now() - interval '2 minutes'),
    ('00000000-0000-0000-0000-000000000007'::uuid, now() - interval '1 minute')
) AS fixture(id, queued);
