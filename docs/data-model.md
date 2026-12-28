# Data model, API and contracts

For the implemented local team API, migrations and executable fixture flow,
see [the full-flow runbook](full-flow.md). The broader contracts below also
describe future general-purpose runtime and artifact-storage capabilities;
[progress and limits](progress-through-m5.md) distinguish those from current code.

## 1. Persistence plan (M2+)

The Go API and worker use GORM 2 with its PostgreSQL driver. Use GORM
queries and models for ordinary CRUD. Keep SQL explicit for queue claims,
lease checks, fencing, and idempotent intake, where transaction boundaries
and database constraints determine correctness. Versioned SQL migrations
own the schema.

PostgreSQL is the authoritative durable store; M1A uses a deterministic offline fixture. The first [M2 migration](../migrations/000001_orchestration.up.sql) establishes the core orchestration tables with UUID identifiers and `timestamptz` timestamps. The table map below also describes later additions. Task intake, transactional claiming and fencing, approval and audit write paths, and the API and worker are subsequent M2 work.

Apply pending versions with `DATABASE_URL=... go run ./cmd/migrate`.
The application schema is `agent_orchestrator`; its `schema_migrations` ledger
records each version and checksum once. Repeat invocation is a no-op when
there are no new versions. Direct SQL application is reserved for disposable
test schemas; see [database operations](database.md).
Use the matching down migration only for testing or an explicitly authorized
rollback. It drops all tables and data created by this migration.

| Table | Key fields and purpose |
|---|---|
| organizations | id, name, created_at; initial single organization |
| users | id, external_subject, display_name, state |
| memberships | org_id, user_id, role (admin, project_lead, developer, viewer); unique scope |
| projects | id, org_id, repo_provider, repo_external_id, canonical_url, target_branch, enabled |
| project_members | project_id, user_id, role; unique(project_id,user_id) |
| policy_versions | id, project_id, revision, config_json, digest, created_by, created_at; immutable |
| tasks | id, project_id, owner_id, source, external_issue_id, source_revision, issue_snapshot_ref, created_at; dedup intake key |
| runs | id, task_id, project_id, policy_version_id, base_sha, candidate_sha, state, state_version, queued_at, next_run_at, deadline_at, cancelled_at, stop_reason, plan_digest, tests_digest, worker_id, lease_until, fence_token, updated_at |
| steps | id, run_id, role, stage, attempt, status, runtime, runtime_session_id, operation_key, started_at, ended_at, error_class, error_fingerprint, result_artifact_id |
| approvals | id, run_id, actor_id, kind (plan, tests, publish), decision, base_sha, plan_digest, tests_digest, candidate_sha if applicable, policy_digest, created_at; append-only |
| artifacts | id, run_id, step_id, kind, storage_ref, sha256, size_bytes, visibility, created_at, expires_at |
| checks | id, run_id, candidate_sha or base_sha, test_bundle_digest, check_id, command_id, exit_code, outcome, duration_ms, stdout_artifact_id, stderr_artifact_id, created_at |
| usage_records | id, run_id, step_id, provider, model, reservation_key, tokens_in/out nullable, estimated_cost_minor nullable, actual_cost_minor nullable, currency, measured_at |
| quota_reservations | id, org_id, user_id, run_id, amount_minor, currency, status, expires_at, updated_at |
| webhook_deliveries | provider, delivery_id, payload_digest, received_at, status; unique(provider,delivery_id) |
| publication_operations | id, run_id, target_repo_id, operation_key, branch, base_sha, candidate_sha, pr_number nullable, pr_url nullable, status, reconciled_at |
| audit_events | id, org_id, run_id nullable, actor_type, actor_id, event_type, state_version, reason_code, detail_ref, created_at; append-only |

Run state and lease are separate. Use a unique source request key for issuance (e.g. project + issue ID + immutable revision + authorized trigger identity), webhook delivery dedup for transport, and unique(run_id,stage,attempt)/unique(operation_key) for execution. A deliberately authorized rerun can create a new run with explicit idempotency key; webhook redelivery must not duplicate it. Index runs(state,next_run_at,queued_at), runs(project_id,state), steps(run_id,stage,attempt), artifacts(run_id), audit_events(org_id,created_at), and usage by org/user/run. Use checks for valid states and nonnegative limits. Avoid FK cycles when inserting artifact metadata. Keep policy revisions and approvals immutable.

### Claim / recovery semantics

Migration `000002_run_leases` adds `claim_run(worker, lease_seconds)`,
`renew_run_lease(run, worker, fence, lease_seconds)` and
`finish_run_step(run, worker, fence, state_version, next_state)`.
Use short transactions at PostgreSQL's default Read Committed isolation.
A claim returns no row when nothing is eligible. A rejected renewal returns
NULL, and a rejected finish returns no row. Workers must stop using the run
when either occurs. Finish releases the project slot only after the caller
has verified that its runtime stopped. Expiry alone keeps the slot reserved.
The current finish operation covers planning and implementation transitions.
The worker runtime and reconciliation path still need to adopt this contract.

For integration testing against a disposable database, apply migrations
`000001` and `000002` in order and load `migrations/tests/run_leases_seed.sql`.
Call `claim_run('worker-a', 300)` and `claim_run('worker-b', 300)` in separate
transactions, keeping the first transaction open while the second claims.
Exactly one should return a row. Commit both transactions and run
`migrations/tests/run_leases_assert.sql` with `psql -v ON_ERROR_STOP=1`.
The assertions cover renewal, expired leases, release after reconciliation,
stale state versions and fence tokens, and audit events.

In a short transaction select eligible queued/runnable rows with FOR UPDATE SKIP LOCKED; atomically claim, assign worker, increment fence token and set lease. Reserve quota/concurrency under appropriate lock or unique reservation before dispatch. Commit before external runtime calls. Heartbeat via conditional update on run ID + fence token. State changes require current state_version and matching fence, preventing stale worker commits. Expired lease triggers reconciliation of persisted runtime/session/runner and publication operations; a fence alone cannot terminate external code. Do not permit a replacement run in the same workspace or duplicate external submission until old execution is confirmed stopped/reconciled. Restrict publication to trusted publisher with operation-key fencing and reconcile actual GitHub head/PR.

Control one active execution per repository initially with a transactionally enforced reservation (not merely a local mutex). Multiple waiting approvals may queue; revalidate base when resumed. Use transactions to settle usage/release reservations idempotently. Unknown provider cost remains unknown; conservative caps still bound time and calls. No task is marked successful solely because its lease expired.

## 2. HTTP API (M2/M4+)

Version under /v1; timestamps UTC ISO 8601; pagination with opaque cursor. Require auth + project-level authorization on every endpoint. POST idempotency keys scoped to user/project and action; conflicting payload with same key returns 409. Never expose secrets or raw untrusted output by default.

| Method and route | Result |
|---|---|
| POST /v1/projects/{project_id}/tasks | 202 with task_id, run_id, QUEUED |
| GET /v1/tasks/{task_id} | task snapshot, runs summary |
| GET /v1/runs/{run_id} | state, immutable digests, stop reason, step summaries, check outcome |
| GET /v1/runs/{run_id}/events | paginated audit and state transitions |
| GET /v1/runs/{run_id}/artifacts | authorized metadata, expiring access where supported |
| POST /v1/runs/{run_id}/approvals | kind, decision, relevant digests, expected state_version; 409 on stale |
| POST /v1/runs/{run_id}/cancel | 202, durable intent; later status conveys termination |
| POST /v1/runs/{run_id}/publish | authorized actor + verified candidate SHA, 202; idempotent operation |
| POST /v1/integrations/github/webhook | verify raw-body HMAC, installation/allowlist/event/actor, dedup, enqueue quickly |
| GET /healthz; GET /readyz | liveness; readiness verifies dependencies |

Example manual task request (synthetic):

```json
{
  "title": "Prevent duplicate event credit",
  "description": "Two deliveries of one event must credit exactly once.",
  "base_ref": "main",
  "acceptance": ["Duplicate ID E1, amount 100, final balance 100"],
  "requested_by": "derive from authenticated identity; never trust client value"
}
```

The requested_by string illustrates the boundary; implementation derives it server-side and rejects or ignores a spoofed field. Resolve base_ref to an immutable SHA before approval. Return standardized errors with code, message, request_id and safe details: 400 invalid, 401 unauthenticated, 403 forbidden, 404 unexposed resource, 409 stale/conflicting, 429 quota, 503 unavailable.

## 3. Runtime adapter contract

Proposed Go consumer-side abstraction (illustrative signatures, not source code):

```go
type AgentRuntime interface {
    Start(ctx context.Context, job AgentJob) (RuntimeHandle, error)
    Status(ctx context.Context, handle RuntimeHandle) (RuntimeStatus, error)
    Result(ctx context.Context, handle RuntimeHandle) (AgentResult, error)
    Interrupt(ctx context.Context, handle RuntimeHandle) error
}
```

AgentJob includes run/step IDs, role, workspace reference, base digest, approved scope, prompt/manifest refs, deadline, operation key, token/call budget and tool policy. RuntimeHandle includes provider/session and runner IDs. Status normalizes queued/running/idle/failed/cancelled/unknown; idle only indicates runtime lifecycle, not success. AgentResult includes typed role payload, response digest, usage (nullable) and error classification. Validate JSON schema, limit size, treat any text as untrusted data. Runtime must not receive publisher secret.

Separate RunnerManager owns Create, Inspect, Stop, WaitStopped, Destroy and isolation policy; Stop verifies actual job/session/server process tree reached terminal state. TestExecutor owns ExecChecks against immutable manifest; Publisher owns reconcile/create. Fake adapter provides deterministic results and timeout injection. A second adapter can implement the same consumer contract later without forcing a specific OpenCode transport on workflow.

An agent profile has a stable `agent_id`, a human-readable `display_name`,
a `mode` (`primary` or `subagent`), a configured `model_ref`, and an integer
`priority`. Record the resolved profile, model and effective priority with
each attempt. A delegated attempt also records its parent attempt ID so its
scope and result can be traced. Model references and priority defaults are
configuration values. See [agent profiles and scheduling priority](architecture.md#agent-profiles-and-scheduling-priority).

For OpenCode M1B, verify exact pinned runtime version, CLI help or API contract; document create session/submit/status/events/result/interrupt behavior and any experimental endpoints. Do not reuse unverified examples from older releases. A shared background server may outlive the client, so use dedicated isolated lifecycle or equivalent verified teardown. Record adapter contract tests. Official references: https://opencode.ai/docs/cli/, https://opencode.ai/docs/build/api, https://opencode.ai/docs/permissions. A future Codex adapter may evaluate its noninteractive JSON mode: https://learn.chatgpt.com/docs/non-interactive-mode.

## 4. Example configuration (M2+)

```yaml
# configs/project.example.yaml
version: 1
project:
  name: demo-go-fixture
  repository: example/fixture
  target_branch: main
runtime:
  provider: fake
  # real OpenCode: use a pinned version and approved model
policy:
  concurrency:
    global: 2
    per_repo: 1
  deadlines:
    run_active_seconds: 1800
    step_seconds: 600
    approval_expiry_seconds: 86400
  max_repairs: 2
  max_transport_retries: 3
  budget:
    mode: disabled_for_fake
    # when metered: currency USD, max_cost_minor 200 (owner chooses)
  allowed_paths: ["internal/fixture/**", "go.mod"]
  network: deny_by_default
  require_plan_approval: true
  require_test_approval: true
  require_publish_approval: true
  auto_merge: false
checks:
  - id: all_tests
    argv: ["go", "test", "./...", "-count=1"]
  - id: race
    argv: ["go", "test", "-race", "./...", "-count=1"]
  - id: vet
    argv: ["go", "vet", "./..."]
```

Configuration validation must deny unknown unsafe fields; path patterns are canonicalized relative to workspace, reject escapes/symlinks; argv allowlist is curated, not derived from issue text. Tests may execute arbitrary code, so sandbox restrictions apply to test executor too. System-level security minimums override project settings; members cannot relax them. Secrets supplied via private credential mechanism, separate from this config.

## Live synthetic workflow persistence (issue #31)

Migration12 adds `live_workflows` and `live_operations`. The former stores the
actual approved plan/tests/config and candidate snapshot; the latter records
STARTED before model/container submission, fence-bound completion, native session
identity, logical delegation and reported usage. The live READY trigger requires
complete matching evidence beyond the generic verification row. See the
[live runbook](opencode-live-workflow.md) for lease/cancellation and usage semantics.

## Workspace display names (issue #52 phase A)

Organizations/projects have a `name_version` independent of policy/run versions.
A rename requires the expected name version and current owner/admin/lead scope;
only display metadata changes. `workspace_name_changes` atomically records the
actor, resource, before/after names, resulting version, request digest/key and
timestamp, and supplies the original idempotent replay receipt. Its composite
project/organization reference preserves tenant binding. Audit failure rolls back
the name/version change. See [API and concurrency contract](workspace-name-editing.md).

## Workspace lifecycle (issue #52 phase B)

Organizations/projects retain identity and use `archived_at` plus an independent
`lifecycle_version`; project archive also saves its prior enabled value.
`workspace_lifecycle_changes` is the atomic audit/idempotent receipt. Archive
never deletes task/run/evidence rows and requires absence of active/unknown-stop
work and unresolved publication/quota. Parent archive requires archived children;
restore preserves disabled drafts and leaves sources/project sessions paused.
See [lifecycle API and lock protocol](workspace-archive-restore.md).
