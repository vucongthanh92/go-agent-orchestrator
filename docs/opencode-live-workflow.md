# Live OpenCode workflow — issue #31

The PostgreSQL/API worker now supports an **explicit synthetic-only** OpenCode
profile. The duplicate-credit fixture is the approved scope; arbitrary issue
bodies and repository code are not executed. UI remains on hold for owner docs.

## Runtime and role boundary

Codex primary (`codex-primary`, priority 100) plans and implements; Gemini delegated
subagent (`gemini-assistant`, priority 50) describes frozen test coverage and reviews
read-only. The default profiles are `openai/gpt-5.6-luna#low` and
`google/gemini-3.6-flash#minimal`. During testing the latter returned HTTP503 high
demand. The owner explicitly selected **`google/gemini-3.1-flash-lite#minimal`** for
tests. Choose it with `--gemini-model gemini-3.1-flash-lite`; no provider/model
fallback or account configuration changes happen automatically.

The installed OpenCode2.5.1 contract is pinned. Each role uses an independent
standalone, archived native session. Gemini is an orchestrator-level delegated
role: native invocations use agent mode `all`, not a fabricated native child
session. Parent operation keys preserve delegation in PostgreSQL.

A trusted text-only helper receives only credential HOME and PATH. It runs in a
fresh private directory with all permissions denied and binary policies denying
tools, MCP, plugins, skills and web search. Execution containers never receive
this HOME, database/GitHub credentials or Docker socket. The helper itself is
trusted host code, not the untrusted execution sandbox.

OpenCode steps1 produced an unsupported final model-turn request for Gemini;
steps2 is used with tools denied. The experimental stateless text route could
not resolve models on this installation; the implemented transport is the native
CLI JSON stream. Session IDs are recorded as soon as reported. Observer failure
cancels the runtime. A successful helper return requires terminal JSON events and
confirmed local process-group teardown. Unknown termination quarantines the run.

Role input, JSON Schema (including nested finding object types) and response
example are separate prompt sections. The decoder still rejects wrappers, unknown
fields, trailing data, findings strings and invalid semantic values. No response
is unwrapped or silently coerced. A model saying PASS cannot substitute for checks.

## Frozen verification and bounds

Only a pure `credit.go` function may be generated. The AST gate rejects imports,
globals, additional functions, directives, IO, goroutines, deferred calls and
calls other than `len`/`make`. The model cannot edit acceptance files or commands.
Test-author describes the curated test bundle; it cannot generate a replacement
executable bundle. Human review sees the actual plan, coverage description,
profiles, image and digests through the proposal API.

The digest-pinned verifier runs these unchanged commands under Go1.27.5:

```text
go test -count=1 .
go test -race -count=1 .
go vet .
```

Base must fail both test commands with the specific duplicate-credit assertion
while vet succeeds; candidate must pass all three. Every check uses a fresh
isolated container: CPU1, RAM1GiB/no swap, 128pids, 256MiB workspace, two-minute
check deadline, network none, root filesystem read-only, UID10001, no host mounts.
A compiled-code verifier explicitly opts into an executable workspace; other
RunnerManager workloads default to noexec. A private per-job copy of the trusted
prewarmed Go cache is bounded with the workspace. Exports select only the three
input files and compare frozen bytes after confirmed complete container stop.

There are at most six **logical model requests**, two candidate attempts (one
repair) and three verifier jobs per run. Repeating a candidate stops repair;
high/critical findings block verification even with an approved verdict. Each
model request has a 90-second deadline. OpenCode's `retry` event is metadata, not
a tool call; at most one native provider retry is accepted per logical request
(provider-internal attempts are not a fully observable hard wire-request budget). A second retry,
tool event or unexpected event stops the helper. No automatic retry of an
incomplete durable operation occurs.

## Persistence, authorization and failure recovery

Migration12 adds `live_workflows` (actual bundle and effective config digest) and
`live_operations` (durable model/verifier submissions, fence, profiles, input
prompt digest, delegation, session ID, stop state and reported usage). The schema
remains `agent_orchestrator`; apply pending versions with the tracked migrator
when deploying this change, not repeated raw migration application.

Before any model/container submission, lock the run and validate worker, fence,
state version, unexpired lease and no cancellation. Persist STARTED first.
Completions require the same current worker/fence/lease, allowing cancellation's
state-version update solely to record stop evidence. Heartbeat continues while
roles/checks execute. Cancellation confirms stop before CANCELLED and quota
settlement. Unknown stop or orphan STARTED work becomes NEEDS_HUMAN with a fenced
quarantine and held worker slot/quota; it is never replayed as a fresh attempt.
Runner operation keys contain actual journal job IDs for operator reconciliation.

Plan binding includes base SHA, policy/settings, profiles, protocol and pinned
verifier image. Test binding includes that plan and unchanged frozen files.
Changes invalidate the next stage. Existing API membership/owner/version/digest
approval checks apply; live intake also requires project policy explicitly enabling
both `codex-primary` and `gemini-assistant` (and system settings must allow them).

The SQL live READY guard requires matching verified bundle, completed operation
ledger, base/candidate verifier records and current-fence developer/reviewer
records. A generic forged passed verification row cannot grant READY. Publication
requires separate stored owner authorization and rechecks immutable evidence. It
publishes the actual verified source snapshot to the synthetic branch path, keeping
the old deterministic publisher's candidate checks intact. Publication is a
separate command; there is no automatic push, PR or merge from the worker.

Existing quota units count worker dispatch slices (normally three). Model usage is
additional evidence, not a currency charge: `reported_usage.tokens` is native
reported data or null; `native_retries` counts observed metadata. Unknown token or
monetary usage is not recorded as zero. Six logical calls/time bounds are not a
currency budget. Central provider credentials remain under operator control.

## Local entry points

Build the trusted verifier once; pin its resulting local image ID:

```sh
docker build -f deployments/verifier.Dockerfile -t go-agent-verifier:go1.27.5 .
docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}'
```

After migration and normal team/project enrollment, enable both profiles through
project settings. Start the existing authenticated API and an explicit live worker
(`DATABASE_URL` points to the normal local application DB):

```sh
DATABASE_URL=... API_AUTH_MODE=team go run ./cmd/api
DATABASE_URL=... go run ./cmd/worker --worker-id local-live --live-workflow \
  --opencode /absolute/opencode --credential-home /absolute/provider-home \
  --runner-state-dir /absolute/private/runner-journal --verifier-image IMAGE_ID \
  --gemini-model gemini-3.1-flash-lite
```

Submit the synthetic task using the usual bearer token and idempotency key:

```json
{"runtime":"opencode","fixture_id":"duplicate-credit-v1","title":"Duplicate credit fixture","description":"Synthetic workflow check","base_sha":"IMMUTABLE_TARGET_SHA"}
```

- `POST /v1/projects/{project}/tasks`: idempotent intake; unsupported runtime rejected.
- `GET /v1/runs/{run}/proposal`: actual plan/tests/configuration for owner review.
- `POST /v1/runs/{run}/approvals`: separate plan/tests gates with expected version
  and exact base/plan/tests/policy digests. Never approve unread model output.
- `GET /v1/runs/{run}/operations`: authorized profiles, delegation, session/stop and
  reported usage; raw prompts and credentials are not returned.
- Existing status, cancel, evidence, events, artifacts and publish-authorization
  endpoints retain their project/owner isolation.

`cmd/opencode-workflow` remains an optional synthetic local prototype with its own
private receipt and explicit plan/test digest gates (`--gemini-model` selects the
model explicitly). These receipts do not grant PostgreSQL READY/publication and
are not imported as production approvals. Old protocol receipts require a new
reviewed run; do not erase ambiguous receipts to retry work.

## Verification and boundaries of evidence

Default `go test ./... -count=1`, `go test -race ./... -count=1` and
`go vet ./...` remain offline. PostgreSQL tests create/drop only owned
`agent_orchestrator_test_*` schemas on success and failure:

```sh
TEST_DATABASE_URL=... TEST_PG_CONTAINER=... GAO_VERIFIER_TEST_IMAGE=IMAGE_ID \
  sh scripts/test-postgres.sh
```

Run just the native full flow with explicit credential/billing opt-in:

```sh
TEST_CASE=live TEST_DATABASE_URL=... TEST_PG_CONTAINER=... \
GAO_VERIFIER_TEST_IMAGE=IMAGE_ID \
OPENCODE_LIVE_TEST_BINARY=/absolute/opencode \
OPENCODE_LIVE_TEST_HOME=/absolute/provider-home \
OPENCODE_LIVE_TEST_GEMINI_MODEL=gemini-3.1-flash-lite \
  sh scripts/test-postgres.sh
```

`TEST_CASE=cancel-live` exercises API cancellation with the same runtime opt-in;
`TEST_CASE=safety` checks fencing, quota quarantine, no replay, configuration
invalidation and incomplete evidence rejection. With no runtime opt-in, live
pipeline tests use deterministic model fixtures and actual Docker verification.

Full-flow integration uses an isolated PostgreSQL schema, actual authenticated
HTTP handlers/worker lease loop, synthetic owner approval fixtures, real models
when opted in, and actual isolated Go execution. GitHub publication is mocked,
including lost-response reconciliation, head changes and exact candidate tree
contents. This does not claim real GitHub publication or owner authorization for
an external PR. No production identities or application data are seeded by tests.

The successful Flash-Lite native run completed all roles, independent checks and
mock publication; native API cancellation also confirmed stop/CANCELLED/settlement.
Earlier 3.6-Flash HTTP503 and malformed outputs were rejected, not reclassified
as successes. General-purpose repository coding, remote execution, container
appliance packaging and web UI remain separate work.

References: [OpenCode CLI](https://opencode.ai/docs/cli/commands/),
[permissions](https://opencode.ai/docs/permissions/),
[policies](https://opencode.ai/docs/policies/),
[Google Flash-Lite thinking levels](https://docs.cloud.google.com/gemini/platform/models/gemini/3-1-flash-lite).
