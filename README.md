# go-agent-orchestrator

A Go orchestration service for AI-assisted software development. It coordinates
planning, implementation, independent verification, review and draft pull requests,
with explicit human approvals and durable execution records.

The orchestrator controls scheduling, authorization, quotas and publication.
Coding models return narrowly scoped proposals and source; they cannot approve
work, change frozen tests or merge a pull request.

## What you can use today

| Capability | Current support |
|---|---|
| Task management | Local HTTP API, idempotent intake, status, cancellation and audit/evidence reads |
| Durable workers | PostgreSQL claims, leases, heartbeat, fencing and restart quarantine |
| Access control | Centrally issued bearer tokens, organization/project membership and owner approvals |
| Quotas | Atomic dispatch reservations, usage settlement and concurrency limits |
| Offline workflow | Deterministic `duplicate-credit-v1` fixture; no model calls |
| Live workflow | Explicit OpenCode opt-in for the same synthetic fixture, with separate Codex/Gemini sessions |
| Verification | Frozen Go tests, race tests and vet; disposable Docker verification for live candidates |
| Publication | Separate authorized publisher, verified snapshots, draft PRs and reconciliation |
| Web UI / appliance | Local Docker appliance with GitHub owner sign-in and project-scoped Inbox; some workflow pages remain previews |

**The executable workflow is currently a synthetic integration, not a general
coding service for arbitrary repositories.** It fixes a small duplicate-credit
example by changing only `credit.go`. Published fixture files are additive under
`testdata/published/{run_id}/`; they do not modify the target repository's main
application code. Generic task intake is available, but unsupported work is sent
to `NEEDS_HUMAN` rather than executed.

## Architecture

```mermaid
flowchart LR
    User["User / local CLI"] --> API["Go API: authentication and approvals"]
    GH["GitHub issue webhook"] --> API
    Jira["Jira: planned"] -.-> API
    API <--> DB[("PostgreSQL: agent_orchestrator")]
    Worker["Go worker: scheduling, quotas and leases"] <--> DB
    Worker --> OpenCode["Trusted OpenCode text helper"]
    OpenCode --> Codex["Codex: planner and developer"]
    OpenCode --> Gemini["Gemini: test-author and reviewer"]
    Worker --> Runner["RunnerManager"]
    Runner --> Sandbox["Disposable offline Docker verifier"]
    Publisher["Separate authorized publisher"] <--> DB
    Publisher --> PR["GitHub draft pull request"]
    PR --> Human["Human review and merge"]
```

The API and worker hold database access. The trusted OpenCode helper uses existing
provider credentials, with tools denied. Generated code runs in a separate
network-disabled container without credential HOME, database/GitHub credentials,
host mounts or Docker socket. Only the separate publisher uses GitHub credentials for repository writes.

### Main components

| Component | Responsibility |
|---|---|
| `cmd/api` | Loopback HTTP API, authentication, intake, approvals and evidence |
| `cmd/worker` | Poll eligible work, maintain leases and execute the selected workflow |
| `cmd/migrate` | Apply pending checksummed SQL migrations once |
| `cmd/team-admin`, `cmd/team-member` | Trusted local bootstrap and member enrollment |
| `cmd/publish-fixture` | Publish/reconcile an already authorized synthetic candidate |
| `internal/task`, `internal/workflow` | Task contracts, workflow gates, frozen acceptance and role output validation |
| `internal/worker`, `internal/store/postgres` | Worker lifecycle and GORM 2 persistence; explicit SQL for transactional claims/fencing |
| `internal/agent`, `internal/provider/opencode` | Named model profiles, role contracts and supervised OpenCode JSON sessions |
| `internal/runner/sandbox` | Bounded workspace, Docker isolation, stop confirmation and durable runner journals |
| `internal/integration/github` | GitHub API transport used by the trusted publisher |
| `migrations/`, `deployments/`, `docs/` | Schema versions, container definitions and detailed operating guides |

The repository is one Go module with separate API and worker binaries. Queue,
quota and local authorization behavior currently lives in worker/HTTP/PostgreSQL
code; `internal/scheduler`, `internal/quota` and `internal/auth` are boundary
scaffolds, not separate deployed services.

## Workflow and human approvals

```mermaid
flowchart TD
    Intake["Create task: idempotency key and immutable base SHA"] --> Plan["Worker plans"]
    Plan --> PA{"Owner approves plan?"}
    PA -->|Approved| Tests["Test design and expected regression on base"]
    PA -->|Rejected| Human["NEEDS_HUMAN"]
    Tests --> TA{"Owner approves frozen tests?"}
    TA -->|Approved| Dev["Developer produces candidate"]
    TA -->|Rejected| Human
    Dev --> Verify["Independent Go test / race / vet"]
    Verify -->|Checks pass| Review["Read-only review"]
    Verify -->|Failed checks and repair budget remains| Dev
    Verify -->|Blocked or repair exhausted| Human
    Review -->|Checks pass and no blocking findings| Ready["READY_FOR_PR"]
    Review -->|Bounded repair allowed| Dev
    Review -->|Budget exhausted or blocked| Human
    Ready --> PublishApproval{"Owner authorizes publication?"}
    PublishApproval -->|Approved| Publish["Separate publisher creates draft PR"]
    Publish --> FinalReview["Human review and repository CI"]
    FinalReview --> Merge["Human merge"]
```

There are normally three worker dispatch slices: planning, test design and
implementation/verification/review. A continuously polling worker waits at the
plan and test approval states. Verification/review gates are persisted during the
last slice; they are not separate independent worker deployments.

Approvals bind to the current state version, base SHA, policy and plan/tests
(and candidate for publication). Changed configuration or stale digests invalidate
the next step. `READY_FOR_PR` means verified evidence exists; it does not publish
or merge anything.

## 1. Try the offline demo

Use **Go 1.27.5**, as pinned in `go.mod`. With the toolchain and dependencies
available locally, this demo needs no database, Docker, OpenCode or credentials:

```sh
go run ./cmd/demo --scenario success --approve-fixture
go run ./cmd/demo --scenario timeout --approve-fixture
```

The success scenario reports `READY_FOR_PR`: the frozen acceptance test fails for
the intended duplicate-credit regression on base and passes on candidate. Timeout
reports `NEEDS_HUMAN` / `TIMEOUT` with no repairs. Both expected outcomes exit 0;
unexpected outcomes or missing approval exit 1; invalid arguments exit 2 in the
compiled binary. The approval flag applies only to the built-in fixture.

This synchronous fake-runtime demo exercises workflow policy. Use the Docker and
native integration tests below to validate isolation and real runtime cancellation.

## 2. Set up the local database and identity

For the persisted workflow, use PostgreSQL and a local shell with Go. Docker is
needed for isolated live verification; `curl` and `jq` are used in the examples.
OpenCode and `gh` are optional until live generation or publication is selected.

Use an existing PostgreSQL database, or start the repository's optional
**database-only** Compose service:

```sh
docker compose -f deployments/compose.yaml up -d
```

Compose publishes PostgreSQL on `127.0.0.1:55432`; an existing server may use 5432.
Its development credentials/image are defined in the Compose file. It does not
package the application or UI. The recorded local integration validation used
the owner's existing PostgreSQL 16.13 container.

Configure your connection and apply pending migrations:

```sh
export DATABASE_URL='postgresql://USER:PASSWORD@127.0.0.1:5432/DATABASE?sslmode=disable'
go run ./cmd/migrate
```

The application uses **one schema, `agent_orchestrator`**. Migration versions and
checksums are tracked; repeating the command applies only new versions. API and
worker startup do not repeat DDL. Do not manually reapply SQL files, load test
seed files into the application schema, or reset a shared database.

Bootstrap an initial local lead with a verified identity subject and your intended
repository. This creates a new organization/project/account; reuse the resulting
IDs rather than running bootstrap again for every session:

```sh
umask 077
export REPOSITORY='YOUR_ORG/YOUR_REPO'
AUTH_DIR=$(mktemp -d "${TMPDIR:-/tmp}/orchestrator-auth.XXXXXX")
go run ./cmd/team-admin --subject local-owner --repo "$REPOSITORY" \
  --quota 30 > "$AUTH_DIR/lead.json"
export PROJECT_ID=$(jq -r '.project_id' "$AUTH_DIR/lead.json")
export OWNER_ID=$(jq -r '.user_id' "$AUTH_DIR/lead.json")
export API_TOKEN=$(jq -r '.token' "$AUTH_DIR/lead.json")
```

The token is printed once to the private file, expires after 24 hours and is stored
only as a digest in PostgreSQL. Keep the file private and store credentials
outside the repository and model prompts. This is trusted local administration,
not OIDC or public self-registration.

To enroll another member, the local administrator can run:

```sh
go run ./cmd/team-member --project "$PROJECT_ID" --actor "$OWNER_ID" \
  --subject another-local-user --role developer --quota 3 > "$AUTH_DIR/member.json"
```

Members use their own token. Membership grants project access; it does not allow
one member to approve another owner's run. Details: [team runbook](docs/full-flow.md).

## 3. Start the API and choose a worker

In a terminal with `DATABASE_URL` configured:

```sh
API_AUTH_MODE=team go run ./cmd/api
```

The API listens on `127.0.0.1:8080`. `/healthz` is liveness and `/readyz` checks the
database. In the client terminal, retain the identity variables from bootstrap:

```sh
export API_URL=http://127.0.0.1:8080
curl -fsS "$API_URL/readyz"
```

Choose exactly one worker mode:

| Mode | Command / behavior |
|---|---|
| Offline fixture | `go run ./cmd/worker --worker-id local-fixture --fixture-workflow` — deterministic implementation; no model calls |
| Live synthetic | Use the explicit OpenCode command below; models generate proposals/source, Docker independently verifies |
| Handoff | `go run ./cmd/worker --worker-id local-handoff --handoff-only --once` — claim eligible work and send it to `NEEDS_HUMAN` |

Use a unique worker ID per process. Add `--once` to execute one eligible slice
and exit; otherwise the worker polls. Lease loss interrupts the active step.
Expired/uncertain work is held for reconciliation rather than replayed.

### Optional: enable live OpenCode generation

Use the verified **OpenCode 2.5.1** CLI with provider credentials already configured
for Codex and Gemini. Model calls may incur charges. The default profiles are
Codex `openai/gpt-5.6-luna#low` (primary, priority 100) and Gemini
`google/gemini-3.6-flash#minimal` (delegated subagent, priority 50). The owner selected
`google/gemini-3.1-flash-lite#minimal` for lightweight tests after 3.6-Flash returned
HTTP 503; the command below selects it explicitly. There is no automatic fallback.

First enable the named profiles in project policy. The example uses revision 1
from a **fresh bootstrap**; for later updates use the revision returned by your
last settings change. Configuration changes invalidate existing run approvals.

```sh
curl -fsS -X PUT "$API_URL/v1/projects/$PROJECT_ID/settings" \
  -H "Authorization: Bearer $API_TOKEN" -H 'Content-Type: application/json' \
  --data '{"expected_revision":1,"config":{"enabled_profiles":["fixture","codex-primary","gemini-assistant"]}}'
```

Build the trusted verifier once, then pin its local image ID:

```sh
docker build -f deployments/verifier.Dockerfile -t go-agent-verifier:go1.27.5 .
export VERIFIER_IMAGE=$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')
```

Start a live worker in a terminal with `DATABASE_URL` and `VERIFIER_IMAGE` set:

```sh
go run ./cmd/worker --worker-id local-live --live-workflow \
  --opencode /absolute/path/to/opencode \
  --credential-home /absolute/path/to/provider-home \
  --runner-state-dir /absolute/private/runner-journal \
  --verifier-image "$VERIFIER_IMAGE" --gemini-model gemini-3.1-flash-lite
```

The native sessions are independent. Subagent is the orchestrator's delegated
role; native CLI agent mode is `all`, not a fabricated parent/child session.
The helper denies tools and validates strict role JSON. Only a pure fixture
function can reach execution; frozen tests are outside model control.

Verification containers have network disabled, read-only root, CPU/RAM/process/
workspace/time limits and complete-stop confirmation. Quarantine plus
`NEEDS_HUMAN` retains the slot/quota if stop cannot be confirmed. The default
RunnerManager workspace is noexec; compiled verification explicitly opts into exec.
See [live execution and recovery](docs/opencode-live-workflow.md).

## 4. Submit a task and review each gate

Resolve the immutable target-branch commit SHA yourself; the API does not resolve
branch names. For example, in an authorized local checkout of the target repo with its target
branch checked out:

```sh
export BASE_SHA=$(git rev-parse HEAD)
```

Send an offline fixture task (save the returned `task_id` and `run_id`):

```sh
curl -fsS -X POST "$API_URL/v1/projects/$PROJECT_ID/tasks" \
  -H "Authorization: Bearer $API_TOKEN" -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: duplicate-credit-001' \
  --data "{\"fixture_id\":\"duplicate-credit-v1\",\"title\":\"Duplicate credit check\",\"description\":\"Approved synthetic fixture\",\"base_sha\":\"$BASE_SHA\"}" \
  > "$AUTH_DIR/task.json"
export RUN_ID=$(jq -r '.run_id' "$AUTH_DIR/task.json")
```

For the live worker, add **`"runtime":"opencode"`** to the JSON and use a new
idempotency key. Use the matching worker mode for your tasks. Replaying the same
key/payload returns the original receipt; changing that payload returns 409.
The default fixture worker will not run a live request.

Read status and the actual proposal before approving:

```sh
curl -fsS -H "Authorization: Bearer $API_TOKEN" "$API_URL/v1/runs/$RUN_ID"
curl -fsS -H "Authorization: Bearer $API_TOKEN" "$API_URL/v1/runs/$RUN_ID/proposal"
```

At `WAITING_PLAN_APPROVAL`, inspect the plan, allowed paths and live configuration.
Prepare a plan approval from the **current** status:

```sh
curl -fsS -H "Authorization: Bearer $API_TOKEN" "$API_URL/v1/runs/$RUN_ID" \
  | jq '{kind:"plan",decision:"approved",expected_state_version:.state_version,base_sha,plan_digest,policy_digest}' \
  > "$AUTH_DIR/approval.json"
```

After reviewing the proposal and approval file, submit your decision:

```sh
curl -fsS -X POST "$API_URL/v1/runs/$RUN_ID/approvals" \
  -H "Authorization: Bearer $API_TOKEN" -H 'Content-Type: application/json' \
  --data-binary @"$AUTH_DIR/approval.json"
```

The next slice proves the regression on base and reaches `WAITING_TEST_APPROVAL`.
Review the frozen files, commands, coverage description and tests digest. Build
and review a new approval file, then send it using the same POST command:

```sh
curl -fsS -H "Authorization: Bearer $API_TOKEN" "$API_URL/v1/runs/$RUN_ID" \
  | jq '{kind:"tests",decision:"approved",expected_state_version:.state_version,base_sha,plan_digest,tests_digest,policy_digest}' \
  > "$AUTH_DIR/approval.json"
```

The implementation slice runs the same frozen checks on candidate and performs
read-only review. A bounded repair may run; repeated candidates, exhausted limits
or high/critical findings block success. Only matching verified evidence can reach
`READY_FOR_PR`, with an additional PostgreSQL guard for live operation records.

### Status, evidence and cancellation

| Endpoint | Use |
|---|---|
| `GET /v1/tasks/{task}` | Runs belonging to the task |
| `GET /v1/runs/{run}` | State/version, digests, cancellation and stop reason |
| `GET /v1/runs/{run}/proposal` | Actual plan, tests and live profiles/image for review |
| `GET /v1/runs/{run}/evidence` | Verification report; `current:false` after invalidation |
| `GET /v1/runs/{run}/operations` | Live model/check submissions, delegation, native sessions, stop state and reported usage |
| `GET /v1/runs/{run}/events` | Paginated audit events; optional `cursor` |
| `GET /v1/runs/{run}/artifacts` | Artifact metadata, not arbitrary private file URLs |
| `GET /v1/projects/{project}/usage` | Current user's dispatch quota and usage |
| `POST /v1/runs/{run}/cancel` | Request cancellation; the worker confirms stop before `CANCELLED` |

All project/run reads and writes enforce the configured identity and membership.
To cancel an owned run:

```sh
curl -fsS -X POST -H "Authorization: Bearer $API_TOKEN" "$API_URL/v1/runs/$RUN_ID/cancel"
```

Quota units count worker dispatch slices, normally three per successful run.
Native token/retry reports are additional evidence; unknown monetary/token usage
is not treated as zero. Call/time limits are not a currency spending ceiling.
Do not delete an uncertain operation or start a replacement to bypass quarantine.

## 5. Authorize and publish separately

At `READY_FOR_PR`, review candidate evidence and repository target. Prepare a new
publication approval from current status:

```sh
curl -fsS -H "Authorization: Bearer $API_TOKEN" "$API_URL/v1/runs/$RUN_ID" \
  | jq '{kind:"publish",decision:"approved",expected_state_version:.state_version,base_sha,plan_digest,tests_digest,policy_digest,candidate_sha}' \
  > "$AUTH_DIR/publish.json"
```

Only after deciding to publish to that repository, submit the authorization:

```sh
curl -fsS -X POST "$API_URL/v1/runs/$RUN_ID/publish" \
  -H "Authorization: Bearer $API_TOKEN" -H 'Content-Type: application/json' \
  --data-binary @"$AUTH_DIR/publish.json"
```

With an existing authorized `gh` login, invoke the separate trusted publisher:

```sh
go run ./cmd/publish-fixture --run-id "$RUN_ID" --repo "$REPOSITORY"
```

It verifies the approved base is still current, publishes the verified fixture
snapshot and creates a **draft** PR. Live fixture branches use
`issue/31/fixture-{run_id}`; deterministic fixture branches use
`issue/25/fixture-{run_id}`. Existing different heads are not overwritten.

A lost create response is reconciled through the same operation/branch; rerun the
same publisher command rather than creating a new run. Changed heads invalidate
old evidence. While publication is unresolved, reconcile it before attempting
conflicting cancellation/configuration changes. Repository CI and human review
remain separate; **there is no automatic merge**.

## Web development foundation

The owner-provided Warm Editorial design is now available as a small React +
TypeScript + Vite foundation in `web/`. It includes routes, typed components,
CSS Modules/design tokens, TanStack Query, local fonts and desktop/mobile tests.
Run-preview data is visibly synthetic; its approval controls are disabled. The
separate `/inbox` route can use real local data after explicit pairing.

```sh
cd web
npm ci
npm run dev
# Read-only preview at http://127.0.0.1:5173/preview
```

`npm run build` produces ignored static assets. `npm run serve:go` serves the
embedded preview at http://127.0.0.1:8081/preview without a database. For the existing API, build
assets first, then use `go run -tags webassets ./cmd/api` with the usual database
and auth configuration. Ordinary Go/API builds remain usable without Node or
frontend output. This is not the combined application/PostgreSQL appliance.

See [web commands](web/README.md), [web architecture/scope](docs/web/foundation.md)
and the [Vietnamese React learning path](docs/web/react-learning.vi.md), which
connects each concept to the actual source files. Authenticated API UI, owner
mutation screens and project discovery are subsequent scoped slices.

## Tests and operational troubleshooting

Default checks are offline; they do not call models or require real credentials:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

Database integration provisions owned `agent_orchestrator_test_*` schemas and
cleans them after success/failure. Set a local test connection without
`search_path`, its Docker container ID, and the verifier image for live-profile
Docker tests:

```sh
TEST_DATABASE_URL=... TEST_PG_CONTAINER=... GAO_VERIFIER_TEST_IMAGE="$VERIFIER_IMAGE" \
  sh scripts/test-postgres.sh
```

Model fixtures are the default. Real provider calls require additional explicit
opt-in; see [native full-flow commands](docs/opencode-live-workflow.md) and
[recorded validation](docs/issue-31-validation.md). Those native acceptance tests
use synthetic owner approvals and **mock GitHub publication**. They do not claim
that a real PR was published. Application data and migration ledger are untouched.

| Symptom | Next action |
|---|---|
| `401` | Check token validity/expiry; use the correct member token |
| `404` for project/run | Check identity, ownership/membership and resource IDs |
| `409` on intake/approval/settings | Check idempotency payload or re-read the current version/digests |
| Waiting at approval | Read the proposal and submit the matching owner decision |
| No claim / exhausted quota | Check eligibility, dispatch usage, held slots and enabled profiles |
| Invalid role JSON | Inspect scoped evidence/operations; do not weaken the decoder |
| Provider 503 / retry limit | Stop at the configured bound; explicitly choose another supported profile or wait |
| `NEEDS_HUMAN` / unknown stop | Reconcile the recorded process/container; retain quarantine until stop is proven |
| Migration checksum mismatch | Restore the applied migration and add a new version; do not erase ledger rows |

## Further reading and roadmap

- [Local appliance user guide](docs/local-appliance-user-guide.md) covers setup, sign-in, workspace use and restart.
- [L1 appliance reference](docs/l1-appliance.md) describes deployment and acceptance checks.
- [L2 workspace and connections](docs/l2-workspace-connections.md) covers repository access, task sources and sync.
- [L3 real repository workflow](docs/l3-real-repository-workflow.md) covers the current milestone, starting with execution profiles.
- [L0 acceptance review](docs/l0-acceptance.md) and [issue conventions](docs/issue-conventions.md).
- [Local Single-User v1 plan](docs/local-single-user-v1-plan.md) and [L0 stabilization evidence](docs/l0-stabilization.md).
- [Live OpenCode workflow](docs/opencode-live-workflow.md): runtime, security, limits and native test opt-in.
- [Full-flow/team guide](docs/full-flow.md): deterministic workflow, membership and publication reconciliation.
- [Database operations](docs/database.md): one schema, tracked migrations, test cleanup and recovery limits.
- [RunnerManager](docs/runner-manager.md): isolated workspaces, resource bounds and stop confirmation.
- [Architecture](docs/architecture.md), [workflow](docs/workflow.md), [data model](docs/data-model.md), [security](docs/security.md).
- [Implementation plan](docs/implementation-plan.md) and [M2–M5 history](docs/progress-through-m5.md).
- [Local-first plan](docs/local-first.md): one user managing multiple projects/organizations; a future persistent Docker container bundles app/PostgreSQL and later UI, with separate disposable sandboxes.

The application/database/UI appliance is not shipped by the database-only Compose
file. Jira integration, arbitrary repository coding and the complete authenticated web
UI remain future work. The Orca study and owner-provided Warm Editorial files
are design references; the approved frontend foundation is tracked in issue #34. Repository contributors follow [AGENTS.md](AGENTS.md): track
work in an issue, use `issue/{id}/{name}`, preserve verification gates and obtain
explicit authorization for publication/deployment.

### Interactive localhost UI

The `/demo` route now supports a synthetic task-to-draft walkthrough, including
separate mock plan/test/publication confirmations, cancellation and reset.
Run `cd web && npm ci && npm run dev`, open http://127.0.0.1:5173/preview, and select
**Start interactive demo**. No database or model credentials are needed.
See [local UI walkthrough](docs/web/local-demo.md).

The mock workspace also offers **My Tasks**, **Project tasks**, project/member
switchers and task detail with requester/assignee/approver and run history.
See [multi-project walkthrough](docs/web/multi-project-demo.md).

**Tokens & budgets** (`/usage`) adds synthetic task/agent token consumption,
remaining orchestrator allowances and budget reset history. It does not represent
provider/subscription quota. See [token usage demo](docs/web/token-usage-demo.md).

### Native CLI provider adapters (offline)

Separate Claude Code, Codex CLI and Gemini CLI adapters and agent profile routing
are available for offline protocol tests. Try `go run ./cmd/provider-demo -provider codex` (or `claude` / `gemini`). No native CLI or model is launched. Live activation
requires a verified executor, pinned contracts and persisted approval integration;
the assigned worker is separately enabled with `--assigned-cli-config`. See [CLI provider guide](docs/cli-providers.md).

The [task role assignment guide](docs/task-role-assignments.md) describes per-task
Planner/Developer/Test Author/Reviewer choices, Docker Test Executor and Go
Publisher. Codex may draft PR content as an optional Publication Author; only Go
publishes after approval. Validate the synthetic assignment structure offline:
`go run ./cmd/provider-demo -task-plan configs/task-roles.example.json`.


### Per-task CLI worker

The opt-in `--assigned-cli-config` worker mode now routes task roles through
persisted assignment/config bindings. Offline PostgreSQL/Docker full flow covers
provider-role swaps, stale assignments, frozen tests and approved mock publishing.
A native Claude Haiku connectivity probe also succeeded with tools disabled.
See [assigned worker setup and verified limits](docs/assigned-worker.md).

### Local owner onboarding direction

The intended first-run experience is sign up/sign in → local workspace →
organization → project → connect repository → import issues/tickets → create task.
One owner can manage multiple organizations/projects; team/cloud onboarding is
later work. The current preview has one fixed synthetic owner and no Demo member
selector; it does not implement login or source import. See
[local onboarding and GitHub/Jira intake](docs/local-onboarding.md).

### Public webhook intake foundation

`cmd/webhook` serves a separate webhook-only upstream for a public HTTPS proxy.
Signed GitHub Issues and Jira Cloud shared-secret deliveries are deduplicated and
stored in PostgreSQL Inbox revisions; they never create tasks or call models by
themselves. The private API lists Inbox items and explicitly converts an accepted
revision to one task. Existing project identity/bootstrap is required; browser
onboarding remains pending. See [setup and limits](docs/public-webhooks.md).

For development without cloud/public port exposure, issue #44 also verified
`gh webhook forward` through the actual signed receiver and private Inbox API.
The opt-in smoke creates a synthetic issue and cleans its hook/schema afterward;
no model runs. See [GitHub CLI forwarding acceptance](docs/public-webhooks.md#authorized-github-cli-forwarding-acceptance).

### Web Issue Inbox

Open `/inbox` on the local API with `LOCAL_UI_ORIGIN` explicitly enabled. A
trusted `cmd/ui-pair` code creates a project-scoped HttpOnly session; the browser
can inspect signed receipts/requests and confirm one queued task. No API token,
provider secret or publish permission is passed to the UI. Other pages remain
previews. See [setup, limits and validation](docs/web/inbox.md).

### GitHub sign-in and workspace setup

For single-owner local GitHub login, organization → project → public repository
onboarding, see [setup and OAuth App registration](docs/github-login.md).
Use a separate OAuth App from Courier, with callback
`http://127.0.0.1:8080/v1/ui/auth/github/callback`. The existing
[project pairing / signed Inbox](docs/web/inbox.md) remains available.
Other management screens still show labeled preview data.

Workspace now opens **Workspace Management** at `/`: create/select local
organizations and projects, connect a public repository and open its Inbox.
There is no separate Workspace setup sidebar item. Existing `/onboarding`
bookmarks redirect to Workspace; synthetic demo content lives at `/preview`.
Edit/delete management actions are planned for a later scoped change.

Workspace Management supports **Edit organization** and **Edit project** for
local display names, with version conflicts, safe retries and atomic audit.
See [name editing and migration 16](docs/workspace-name-editing.md).
Repository bindings and task/run history stay unchanged; Archive/Restore is later work.

Workspace Management also supports reversible **Archive/Restore**, blocked by
unfinished or unconfirmed-stop runs and unresolved publication/quota work.
Task/run history remains available; see [lifecycle, migration 17 and source/session behavior](docs/workspace-archive-restore.md).
