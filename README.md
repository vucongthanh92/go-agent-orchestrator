# go-agent-orchestrator
A Go-based multi-agent orchestration platform designed to automate software development workflows, from task planning and code implementation to testing, code review, and pull request creation, with resource management and human-in-the-loop approval.

## M1A offline demo

Use Go 1.27.5. Once the toolchain is installed, the demo needs no network,
database, Docker, or credentials. The approval flag applies only to the built-in
synthetic plan and frozen test.

```sh
go run ./cmd/demo --scenario success --approve-fixture
go run ./cmd/demo --scenario timeout --approve-fixture
```

The success scenario reports `READY_FOR_PR` after the same acceptance test
detects duplicate credit on the base and passes on the candidate. The timeout
scenario reports `NEEDS_HUMAN` with reason `TIMEOUT`, matching base and
candidate IDs, and zero repairs. Both expected outcomes exit 0. Unexpected
outcomes or missing approval exit 1, and invalid arguments exit 2 when running
the compiled binary directly.

The demo runs only the built-in fixture from temporary directories. Its
synchronous fake runner and deterministic reviewer exercise workflow policy.
These results do not establish sandbox containment or live OpenCode cancellation.

## M2 PostgreSQL worker

Apply all `migrations/*.up.sql` in filename order to a disposable PostgreSQL schema. Set
`DATABASE_URL` in the environment and point its `search_path` at that schema.

```sh
go run ./cmd/worker --worker-id local-worker --handoff-only --once
```

The worker claims one eligible run and uses its lease and fencing token for
database updates. The explicit handoff mode sends claimed runs to
`NEEDS_HUMAN` until the planner is available. Omit `--once` to poll continuously
in handoff mode. Lease loss cancels the active step. A run with an expired
lease stays reserved for reconciliation.

To run the PostgreSQL integration test, seed a fresh
`m2_go_worker_check_*` schema with `migrations/tests/run_leases_seed.sql`
after applying all migrations. Set `WORKER_TEST_DATABASE_URL` to that schema
and run `go test ./internal/store/postgres -run TestWorkerPostgresLifecycle -count=1`.
The test consumes the two seeded runs and deliberately expires the second lease.

## M2 local task intake API

Apply all migrations, then configure `DATABASE_URL`, `API_AUTH_MODE=development`,
`API_PROJECT_ID`, `API_OWNER_ID`, and `API_TOKEN`. The token must be at least
32 bytes. The project must be enabled and have a policy revision, and the
configured owner must exist. Run `go run ./cmd/api` to listen on
`127.0.0.1:8080` with this single development identity.

Send `POST /v1/projects/{project_id}/tasks` with a bearer token and an
`Idempotency-Key` header. The JSON body accepts `title`, `description`,
an immutable commit ID in `base_sha`, and an optional `acceptance` list.
A matching replay returns the original `202` receipt. Reusing the key for
a different request returns `409`. The API stores the request and queues
its first run atomically. Callers supply an already-resolved commit ID.

For the integration test, apply all migrations in a fresh
`m2_intake_check_*` schema, load `migrations/tests/run_leases_seed.sql`,
and point `INTAKE_TEST_DATABASE_URL` at that schema. Run
`go test -race ./internal/httpapi -run TestPostgresIntakeIdempotency -count=1`.

## Team API and full flow through M5

Use `API_AUTH_MODE=team` for persisted bearer credentials, project membership,
owner approvals, quota and usage tracking. Trusted local administrators bootstrap
a team with `cmd/team-admin` and enroll members with `cmd/team-member`; members
do not configure their own OpenCode runtime. Tokens expire after 24 hours and
are stored as digests. Keep bootstrap output private.

The runnable workflow uses the explicit `duplicate-credit-v1` synthetic fixture:
intake → plan approval → test approval → independent Go test/race/vet → review
→ publish approval → draft PR. `cmd/worker --fixture-workflow` never executes
ticket text or arbitrary repository code. The OpenCode adapter remains a separate
opt-in; the default team workflow makes no model calls.

See the [full-flow runbook](docs/full-flow.md) for commands, API payloads and
the validation matrix, and [progress and limits](docs/progress-through-m5.md)
for the exact supported scope. PR #24 remains subject to owner review and merge.
