# Local team workflow and review runbook

This is a synthetic local acceptance flow. Only the built-in
`duplicate-credit-v1` profile can produce a publishable candidate. Arbitrary
repository execution is not enabled. API/worker hold database credentials;
the fixture verifier receives a restricted environment without those credentials.
GitHub credentials are used only by the separate trusted publisher.

## Database and credentials

Use Go from `go.mod` and the application schema `agent_orchestrator`. Local Compose starts
only the database (`docker compose -f deployments/compose.yaml up -d`), on
loopback port 55432, with example development credentials and a persistent
volume. Existing PostgreSQL can also be used with a new schema; do not reset
an existing database. Run `DATABASE_URL='<your local URL>' go run ./cmd/migrate`.
The command creates the application schema and applies each version only once,
with checksums and a transaction lock. Do not load `run_leases_seed.sql` for
manual use; it is a test fixture. Down migrations are destructive and are not
part of startup. See [database operations](database.md).

Set `DATABASE_URL` to the database; the default search path is `agent_orchestrator`.
Run the trusted bootstrap locally, with a verified identity subject:

```sh
umask 077
go run ./cmd/team-admin --subject local-review-lead \
  --repo vucongthanh92/go-agent-orchestrator --quota 30 > /tmp/team-lead.json
```

The output contains organization/project/user IDs and a new token, printed
once. Keep it private; never commit or paste it into a prompt. The database
stores only SHA-256 token digests. This is centrally issued local authentication,
not OIDC, self-registration or a deployed identity service. The CLI is trusted
administration and requires database access.

An admin who is also project lead can enroll a verified second identity:

```sh
go run ./cmd/team-member --project "$PROJECT_ID" --actor "$LEAD_USER_ID" \
  --subject local-review-member --role developer --quota 3 > /tmp/team-member.json
API_AUTH_MODE=team go run ./cmd/api
```

Each member uses their own bearer token. API binds to `127.0.0.1:8080`.
`GET /healthz` is liveness, `GET /readyz` checks the database. The old single
identity adapter requires explicit `API_AUTH_MODE=development` and is not team
authentication. Unknown or missing auth modes prevent startup.

## Intake and explicit approvals

Send authenticated `POST /v1/projects/{project_id}/tasks` with
`Idempotency-Key: review-fixture-1` and this JSON (replace the immutable SHA):

```json
{
  "fixture_id": "duplicate-credit-v1",
  "title": "Synthetic duplicate-credit check",
  "description": "Use the approved built-in fixture only",
  "base_sha": "<current target-branch commit SHA>"
}
```

The fixture is additive test data, not a patch generated for that repository's
application. Description/acceptance text cannot redefine its frozen contract.
Omit the fixture ID for generic intake, but the fixture worker will stop such a
run for human handling. Intake replay returns the original task/run receipt;
changing the payload under the same key returns 409.

Run one bounded slice at a time; use a fresh worker ID for each process:

```sh
go run ./cmd/worker --worker-id review-planner --fixture-workflow --once
```

Read `GET /v1/runs/{run_id}` and `GET /v1/runs/{run_id}/proposal`. Review the
plan and allowed paths before sending `POST /v1/runs/{run_id}/approvals`:

```json
{
  "kind": "plan",
  "decision": "approved",
  "expected_state_version": 0,
  "base_sha": "<from current status>",
  "plan_digest": "<from proposal/status>",
  "policy_digest": "<from status>"
}
```

Replace the example version with the exact current version. Run another worker
slice. The test-author slice independently proves the regression on the broken
fixture base. Review the proposal's acceptance files, commands and toolchain.
Approve `kind: tests` with current version and `tests_digest` as well as the
same base/plan/policy. Stale or wrong digests return 409. A different member
cannot approve another owner's run, even with write membership.

Run a third worker slice. The deterministic developer changes only `credit.go`.
The independent executor runs normal tests, race tests and vet on both base
and candidate; the regression-specific failure must occur on base and the
same frozen bundle must pass on candidate. Scope and candidate digests are
checked before/after execution and review. Only matching persisted evidence
allows the fenced transition to `READY_FOR_PR`.

Read `/evidence`, `/events` (optional opaque `cursor`), and `/artifacts` under
the run. Evidence is a bounded synthetic report; artifacts expose metadata,
not arbitrary storage URLs or private filesystem paths. Historical evidence
is returned with `current: false` after invalidation. Check details include
argv, exit codes, output digests and duration. Raw command output is not served.

## Authorized publication and reconciliation

Publication requires a separate owner decision. Send
`POST /v1/runs/{run_id}/publish` with `kind: publish`, `decision: approved`,
current `expected_state_version`, and exact `base_sha`, `plan_digest`,
`tests_digest`, `policy_digest`, `candidate_sha` from verified status.
Identical publish replay is accepted without a duplicate approval.

Only after explicit authorization for the repository/credential:

```sh
go run ./cmd/publish-fixture --run-id "$RUN_ID" \
  --repo vucongthanh92/go-agent-orchestrator
```

The publisher uses the existing trusted `gh` login. It records its operation
before network calls, requires the approved base still be current, adds only
the verified built-in files under `testdata/published/{run_id}/`, and uses
`issue/25/fixture-{run_id}`. It never overwrites an existing different head.
It finds an existing PR before retrying an ambiguous create response. Retry
the same command to reconcile; do not create another run/branch to work around
an unknown result. Reconciliation observes changed PR heads, merge or close;
it invalidates changed heads instead of accepting old verification. There is
no automatic merge. Human review/CI are separate from fixture verification.

Publication reconciliation is currently invoked by this command, not a
background GitHub event service. While `PUBLISHING`, policy changes,
membership removal and cancellation that would invalidate the operation are
rejected until it has been reconciled. On a stale base/conflicting branch,
stop for operator handling rather than force pushing or rebasing silently.

## Team controls

| Endpoint | Authority / behavior |
|---|---|
| `PUT /v1/projects/{p}/members/{u}` | lead; `{role, limit_units}`; cannot reduce below used+reserved |
| `DELETE /v1/projects/{p}/members/{u}` | lead; revoke membership and invalidate/stop affected work |
| `PUT /v1/projects/{p}/settings` | lead; `{expected_revision, config}` |
| `PUT /v1/organizations/{o}/settings` | organization admin; same versioned input |
| `GET /v1/projects/{p}/usage` | own limit, reserved and used dispatch units |
| `PUT /v1/me/preferences` | own `{notifications: true/false}` only |
| `DELETE /v1/me/token` | revoke the current bearer token |

Settings allow `enabled_profiles` (`fixture`, `codex-primary`,
`gemini-assistant`); system settings also allow `global_concurrency` (1–32,
default 2). Project settings cannot override a disabled system profile.
Unknown settings are rejected. Profiles for live OpenCode are names reserved
for the separate adapter; enabling one does not enable arbitrary coding jobs.
Policy changes invalidate downstream approval and evidence. Active runs get
durable stop intent and retain reservations until teardown is confirmed.

Each fixture dispatch reserves one abstract unit transactionally with claim,
settles one unit atomically with completion, and deduplicates by run/fence.
The normal complete workflow consumes three units. These units are not model
tokens, subscription entitlement or dollar cost. Monetary cost remains unknown;
the default flow makes no model requests. Global active work defaults to two,
one per canonical repository and one per owner. Orphaned runs retain their
slots and reservation; this intentionally blocks replacement work on uncertainty.

Worker steps are bounded to ten minutes; the adapter separately caps a live
command to five. Repairs allow at most two, re-run frozen checks/review, and
stop on an unchanged candidate or repeated finding. Terminal/report output
and persisted stop reasons provide local notification; preference storage
does not imply an email/Slack delivery integration.

## Repeatable checks

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER='<your existing PostgreSQL container ID>' \
  ./scripts/test-postgres.sh
```

The script creates isolated `agent_orchestrator_test_*` schemas, seeds only
synthetic data and runs twelve race-enabled integration cases, including
concurrent/repeated tracked migration. Each owned test schema is dropped on
completion or handled failure/interruption. The application and unrelated
schemas are preserved. Default GitHub calls are fake, including a deliberately lost
PR-create response. A live publication test is separately opt-in:
`FULLFLOW_GITHUB_REPO=owner/repo` with `TestDurableFullFlow` and a fresh
`agent_orchestrator_test_fullflow_*` schema, only after repository authorization. It creates
a real draft PR and branch; this is not part of CI or ordinary unit tests.

CI runs Go tests/race/vet and the PostgreSQL suite against PostgreSQL 19.0.
Local checks also cover the owner's existing PostgreSQL 16.13. CI results
must be inspected on PR #24; adding a workflow file alone does not prove it ran.
