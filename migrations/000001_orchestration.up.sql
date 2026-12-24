BEGIN;

CREATE TABLE organizations (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id uuid PRIMARY KEY,
    external_subject text NOT NULL UNIQUE,
    display_name text NOT NULL
);

CREATE TABLE projects (
    id uuid PRIMARY KEY,
    org_id uuid NOT NULL REFERENCES organizations(id),
    repo_provider text NOT NULL,
    repo_external_id text NOT NULL,
    canonical_url text NOT NULL,
    target_branch text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    UNIQUE (org_id, repo_provider, repo_external_id)
);

CREATE TABLE policy_versions (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(id),
    revision bigint NOT NULL CHECK (revision > 0),
    config_json jsonb NOT NULL,
    digest text NOT NULL,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, revision),
    UNIQUE (project_id, id)
);

CREATE TABLE tasks (
    id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(id),
    owner_id uuid NOT NULL REFERENCES users(id),
    source text NOT NULL,
    request_key text NOT NULL CHECK (request_key <> ''),
    request_digest text NOT NULL,
    source_revision text NOT NULL,
    issue_snapshot_ref text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, id),
    UNIQUE (project_id, owner_id, source, request_key)
);

CREATE TABLE runs (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL,
    project_id uuid NOT NULL,
    policy_version_id uuid NOT NULL,
    base_sha text NOT NULL,
    candidate_sha text,
    state text NOT NULL DEFAULT 'QUEUED' CHECK (state IN (
        'QUEUED', 'PLANNING', 'WAITING_PLAN_APPROVAL', 'TEST_DESIGN',
        'WAITING_TEST_APPROVAL', 'IMPLEMENTING', 'VERIFYING', 'REVIEWING',
        'RETRYING', 'READY_FOR_PR', 'PUBLISHING', 'PR_CREATED', 'HUMAN_REVIEW',
        'MERGED', 'NEEDS_HUMAN', 'CANCELLED', 'FAILED'
    )),
    state_version bigint NOT NULL DEFAULT 0 CHECK (state_version >= 0),
    fence_token bigint NOT NULL DEFAULT 0 CHECK (fence_token >= 0),
    worker_id text,
    lease_until timestamptz,
    queued_at timestamptz NOT NULL DEFAULT now(),
    next_run_at timestamptz NOT NULL DEFAULT now(),
    deadline_at timestamptz,
    cancel_requested_at timestamptz,
    cancelled_at timestamptz,
    plan_digest text,
    tests_digest text,
    stop_reason text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((worker_id IS NULL) = (lease_until IS NULL)),
    CHECK ((state = 'CANCELLED') = (cancelled_at IS NOT NULL)),
    FOREIGN KEY (project_id, task_id) REFERENCES tasks(project_id, id),
    FOREIGN KEY (project_id, policy_version_id) REFERENCES policy_versions(project_id, id)
);

CREATE INDEX runs_queue_idx ON runs (next_run_at, queued_at, id)
    WHERE state IN ('QUEUED', 'RETRYING') AND cancel_requested_at IS NULL;
CREATE INDEX runs_project_state_idx ON runs (project_id, state);
CREATE INDEX runs_lease_idx ON runs (lease_until) WHERE worker_id IS NOT NULL;

CREATE TABLE steps (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES runs(id),
    role text NOT NULL,
    stage text NOT NULL,
    attempt integer NOT NULL CHECK (attempt > 0),
    status text NOT NULL,
    runtime text,
    runtime_session_id text,
    operation_key text NOT NULL UNIQUE,
    started_at timestamptz,
    ended_at timestamptz,
    error_class text,
    error_fingerprint text,
    UNIQUE (run_id, id),
    UNIQUE (run_id, stage, attempt)
);

CREATE TABLE approvals (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES runs(id),
    actor_id uuid NOT NULL REFERENCES users(id),
    kind text NOT NULL CHECK (kind IN ('plan', 'tests', 'publish')),
    decision text NOT NULL CHECK (decision IN ('approved', 'rejected')),
    base_sha text NOT NULL,
    plan_digest text NOT NULL,
    tests_digest text,
    candidate_sha text,
    policy_digest text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (kind = 'plan' OR tests_digest IS NOT NULL),
    CHECK (kind <> 'publish' OR candidate_sha IS NOT NULL)
);

CREATE TABLE artifacts (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES runs(id),
    step_id uuid,
    kind text NOT NULL,
    storage_ref text NOT NULL,
    sha256 text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes >= 0),
    visibility text NOT NULL DEFAULT 'private' CHECK (visibility = 'private'),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,
    UNIQUE (run_id, id),
    FOREIGN KEY (run_id, step_id) REFERENCES steps(run_id, id)
);

CREATE TABLE checks (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES runs(id),
    subject_kind text NOT NULL CHECK (subject_kind IN ('base', 'candidate')),
    subject_sha text NOT NULL,
    test_bundle_digest text NOT NULL,
    check_id text NOT NULL,
    command_id text NOT NULL,
    exit_code integer,
    outcome text NOT NULL,
    duration_ms bigint NOT NULL CHECK (duration_ms >= 0),
    stdout_artifact_id uuid,
    stderr_artifact_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (run_id, stdout_artifact_id) REFERENCES artifacts(run_id, id),
    FOREIGN KEY (run_id, stderr_artifact_id) REFERENCES artifacts(run_id, id)
);

CREATE TABLE audit_events (
    id uuid PRIMARY KEY,
    run_id uuid NOT NULL REFERENCES runs(id),
    actor_type text NOT NULL,
    actor_id text NOT NULL,
    event_type text NOT NULL,
    state_version bigint NOT NULL CHECK (state_version >= 0),
    reason_code text,
    detail_ref text,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX approvals_run_idx ON approvals (run_id, created_at);
CREATE INDEX checks_run_idx ON checks (run_id, created_at);
CREATE INDEX audit_events_run_idx ON audit_events (run_id, created_at);

COMMIT;
