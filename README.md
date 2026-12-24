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

Apply migrations 000001 and 000002 to a disposable PostgreSQL schema. Set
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
after applying both migrations. Set `WORKER_TEST_DATABASE_URL` to that schema
and run `go test ./internal/store/postgres -run TestWorkerPostgresLifecycle -count=1`.
The test consumes the two seeded runs and deliberately expires the second lease.
