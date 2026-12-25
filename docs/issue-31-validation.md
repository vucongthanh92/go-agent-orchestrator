# Issue #31 validation evidence

Scope: `issue/31/opencode-live-workflow`, based on merged main `040432d` (PR #32).
This records observed tool results, not a runtime/model assertion of success.

## Environment

- Host Go: `go version go1.27.5 darwin/arm64`.
- Execution image: Go1.27.5, built from the pinned official image in
  `deployments/verifier.Dockerfile`; tested local image ID
  `sha256:ca1f1d34f42312105bad1169961bd416ca5b6b165ebc3fb5fdd62e026853bf46`.
- OpenCode:2.5.1, exact version checked before each generation.
- Models: `openai/gpt-5.6-luna#low` primary 100 and owner-selected
  `google/gemini-3.1-flash-lite#minimal` delegated subagent 50.
- Existing local PostgreSQL16.13 (`Debian 16.13-1.pgdg13+1`), explicitly authorized
  by the owner. This is the provided container, not a claim to test the latest
  PostgreSQL major release.
- Go caches: `GOMODCACHE=/private/tmp/go-agent-mod`,
  `GOCACHE=/private/tmp/go-agent-build-cache`.

## Executed checks

| Command | Observed result |
|---|---|
| `go test ./... -count=1` | PASS |
| `go test -race ./... -count=1` | PASS |
| `go vet ./...` | PASS |
| `sh scripts/test-postgres.sh` | All16 isolated-schema cases PASS; every Go integration case uses `-race` |
| `TEST_CASE=live sh scripts/test-postgres.sh` with runtime opt-in | Native Codex/Flash-Lite full flow PASS; last test22.72s |
| `TEST_CASE=cancel-live sh scripts/test-postgres.sh` with runtime opt-in | Native active-session cancellation PASS; test3.11s |
| `go run ./cmd/worker --help` | PASS; explicit live/model/image/journal flags present |
| `git diff --check` | PASS |

Integration environment uses `TEST_DATABASE_URL`, `TEST_PG_CONTAINER` and
`GAO_VERIFIER_TEST_IMAGE`. Native opt-in additionally sets
`OPENCODE_LIVE_TEST_BINARY`, `OPENCODE_LIVE_TEST_HOME`, and
`OPENCODE_LIVE_TEST_GEMINI_MODEL=gemini-3.1-flash-lite`. Connection credentials
and personal HOME paths are intentionally not committed; see the
[runbook](opencode-live-workflow.md) for reproducible commands.

## What the passing tests establish

The native full flow traversed authenticated HTTP handlers, idempotent intake,
PostgreSQL claim/heartbeat/fencing, separate owner-fixture plan/test approvals,
independent native sessions for all four roles, actual isolated Go base/candidate checks,
read-only review, SQL READY guard and exact verified-source mock publication.
Assertions also cover stale approval rejection, pre-approval claim denial,
project isolation for operations/evidence, quota exhaustion, changed configuration,
lost publication response reconciliation and policy invalidation.

Native cancellation waited for a session to exist, submitted API cancellation,
confirmed local runtime stop, reached CANCELLED and settled the dispatch quota.
Additional safety cases proved stale completion is fenced, six-call budget holds,
unknown stop retains worker/quota quarantine, orphan STARTED operations do not
replay, changed configuration dispatches no new model, and a forged generic
verification row cannot grant live READY.

All owned `agent_orchestrator_test_*` schemas and runner containers were absent
after cleanup verification. The existing application schema and its migration
ledger were not changed; migration12 is ready for the normal tracked migrator
when deploying the reviewed branch.

## Rejected attempts and limits

Initial Gemini3.6-Flash role replies with wrappers/wrong types were rejected.
Later attempts returned provider503 high demand and stopped at the bounded retry
limit. The owner explicitly chose Flash-Lite; full nested response schemas and
separate input/example sections then passed without loosening decoding or gates.

GitHub is mocked in these new native tests. No real branch/PR publication or merge
is claimed. Owner approvals here use synthetic identities in disposable schemas;
they do not authorize an external PR. General repository coding, deployment of
the local appliance and UI are outside this fixture integration. Monetary usage
may remain unknown; native token/retry reports are evidence, while existing quota
units remain dispatch slices.
