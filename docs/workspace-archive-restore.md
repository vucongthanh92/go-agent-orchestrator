# Workspace Archive / Restore

Issue #52 phase B adds reversible archive/restore for local organizations and
projects. It does not delete organizations, projects, tasks, runs, evidence or
anything on GitHub. Archive is not cancellation and is not proof that a runtime
stopped.

## Use Workspace Management

Choose **Manage** beside an organization/project in **Workspace** (`/workspace`), then **Archive
organization** or **Archive project**. The server first returns current status
and blocker counts. Type the exact displayed name and confirm only when the
blockers are resolved. Legacy projects without a display name use their repository
URL (or UUID if there is no URL) for confirmation.

An organization can be archived only after all its projects have been archived.
No child project is automatically archived and no run is automatically cancelled.
Use **Show archived workspaces** to find archived records and restore them.
Restore the organization first, then restore individual projects as needed.

**Task & run history → Load history** reads retained records for the selected
project, including while the project/organization is archived. It shows actual
task/run IDs, states and stop reasons with pagination; no preview history is
substituted. Existing authorized task/run read APIs continue to work.

A confirmation that loses its response stays frozen with its original request
key/action/version. Retry sends that exact intent. Refresh reloads current state
before another operation; it does not assert an ambiguous operation succeeded.
Version/permission/blocker conflicts require a fresh inspection and confirmation.
If the server confirmed the action but refreshing failed, refresh only; no second
mutation is sent just to reload the list.

## Archive blockers

| Blocker | Meaning |
| --- | --- |
| Unfinished runs | Any run outside MERGED/CANCELLED/FAILED, including QUEUED, approval waits and NEEDS_HUMAN |
| Runtime stop not confirmed | Worker/lease still retained (even expired), TERMINATION_UNCONFIRMED, STARTED/QUARANTINED or unfinished live operation, or started legacy step without an end |
| Publication needs reconciliation | Publication operation without a confirmed PR URL / MERGED run |
| Unsettled reservations / reserved quota | Reservation settlement or held units remain outstanding |
| Archive child projects first | Organization still contains an unarchived project |
| Restore organization first | Attempt to restore a project whose parent remains archived |

Resolve active work through its existing task/cancellation/reconciliation flow
and inspect retained history. NEEDS_HUMAN/quarantine needs operator reconciliation
and verified stop evidence; archive does not clear a fence, release a lease,
settle quota, fabricate stop evidence or retry publication. Do not force an
archive by rewriting run state/stop markers.

The existing live-operation contract records `FAILED` only for a failed call
whose runtime was confirmed stopped; a missing stop becomes `QUARANTINED`.
An ended FAILED operation alone is therefore not a stop-uncertainty blocker.
STARTED/QUARANTINED or missing `ended_at` is always a blocker, regardless of the
containing run's nominal terminal state.

## What archive and restore change

Successful project archive atomically:

- Records `archived_at` and increments `lifecycle_version`.
- Saves the previous `enabled` value internally and disables the project.
- Pauses its incoming sources, clears active-project selections in owner browser
  sessions, revokes project-pairing sessions and consumes unused pairing codes.
- Appends an immutable actor/action/confirmation/version/timestamp audit receipt.

Tasks/runs, their fences/states, source revisions, approvals, artifact references,
checks, publication evidence, policies, memberships, quota limits and usage are
not removed or rewritten. Source metadata/receipts remain stored; only source
`enabled` is paused. Authorized read access can still be revoked by normal
membership/token administration.

Restore clears `archived_at`, increments the lifecycle version and returns the
project to its previous enabled/disabled setting. A pending unlinked draft stays
disabled. It does not create a binding, grant budget, queue work, publish, start a
model or enable children. **Incoming sources remain disabled and old project
sessions stay revoked.** The owner must explicitly select an eligible restored
project again. Incoming source reactivation remains a separate trusted-admin
operation/source-management follow-up; restoring does not restart a receiver or
`gh webhook forward` process and does not change any remote webhook.

Organization restore leaves all child projects in their current archived state.
There is no hard-delete/purge endpoint in this slice. Do not use rollback SQL as
a substitute for Restore; application migrations are forward-only.

## API and transaction boundary

All browser operations retain owner HttpOnly session + exact Host/Origin and
CSRF checks. Organization admin is required; project operations/history also
require current project lead and non-revoked membership. A project pairing or API
bearer token is not accepted as owner-session authority.

| Method / path | Purpose |
| --- | --- |
| `GET /v1/ui/workspace/{organizations|projects}/{id}/lifecycle` | Current state, confirmation name, version and blockers |
| `POST /v1/ui/workspace/{organizations|projects}/{id}/archive` | Confirmed archive |
| `POST /v1/ui/workspace/{organizations|projects}/{id}/restore` | Confirmed restore |
| `GET /v1/ui/workspace/projects/{id}/history?before={task-uuid}` | Up to 25 retained tasks with run metadata, UUID cursor |

Mutation body, with `Idempotency-Key` and `X-CSRF-Token` headers:

```json
{"confirm_name":"Personal tools","expected_version":0}
```

Use the lifecycle version from inspection, not the display-name version.
A changed confirmation name, stale version, changed request key payload,
ineligible state or remaining blocker returns 409. Successful identical retries
return the original receipt/timestamp after checking current permissions; callers
then reload current state. Invalid input returns 400; missing/revoked session
returns 401; insufficient permissions returns 403. DB failures return a generic
unavailable response, not credentials or raw SQL.

GORM performs owner/resource/permission locking, state checks, version update and
`workspace_lifecycle_changes` insertion in one transaction. Audit insertion
failure rolls back project/source/session changes too. Parent-before-child
locking coordinates organization archive with project creation/restoration.

Database guards share the project lock with new task/run insertion, runtime and
publication operations outside active execution, and reservation creation. Queue
claim already locks the project and requires `enabled`; archiving disables it.
Already-active execution blocks archive by its committed run/lease/operation
state, so heartbeat/stop/settlement do not reverse the existing project/run/quota
lock order just to finish work. GORM quota reservation locks the active project
before taking the quota row. New execution cannot slip through an intake/claim/
archive race, including development intake which bypasses team authorization.

Existing incoming delivery paths lock and require an enabled project/source.
Archived name/owner mutations are rejected; authorized task/run history remains
readable. Database guards protect the execution paths as well as UI visibility.
Trusted DB administration is not an untrusted runner interface; runners still
receive no control-plane database credentials.

## Migration and verification

Tracked migration **17** adds archive metadata and lifecycle versions, the
immutable audit/replay table, eligibility function and execution guards. It does
not change old migration checksums or delete existing records. Review the target
and apply pending versions with the existing private configuration only when
activating this version:

```sh
go run ./cmd/migrate
npm ci --prefix web
npm run build --prefix web
go run -tags webassets ./cmd/api
```

Implementation/tests do not apply migration 17 to the owner's application schema.
All integration fixtures use generated `agent_orchestrator_test_*` schemas with
cleanup on success/failure.

```sh
TEST_CASE=lifecycle-api \
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=postgres-db sh scripts/test-postgres.sh
```

`TEST_CASE=github-ui` adds desktop/mobile synthetic OAuth → edit/link → archive
project → read archived history → archive organization → parent-blocked restore
→ restore parent/project → reload. API cases additionally verify nonempty history
and evidence/usage snapshots, unknown-stop/expired-lease/publication/quota guards,
permission revalidation on replay, audit rollback, disabled-draft restoration,
revoked pairing/source behavior, SQL bypass protection, claim and intake races.
No real model/provider call is required. For mapped PG19 ports set host and
inside-container URLs separately, as in the [name-editing runbook](workspace-name-editing.md).

The full PostgreSQL regression matrix also exercises existing cancellation,
lease recovery, quota, approval and mocked publication contracts with the cached
network-isolated verifier. Existing #35/#42/#45 are separate investigations;
passing checks do not claim to fix those intermittent failures.

### Local verification evidence

Phase B was checked on branch `issue/52/workspace-archive-restore` after PR #53
merged. `npm ci --prefix web --offline` and `npm run check --prefix web` passed
(36 unit tests, formatting, lint, types and build). Default Playwright smoke
passed 14 tests with four opt-in cases skipped; the opt-in desktop/mobile
onboarding/lifecycle cases passed separately against PostgreSQL 16.13 and 19.0.
Screenshots were inspected. The full PostgreSQL regression matrix passed on
19.0, including the lifecycle API checks and the existing worker contracts.

`go test ./... -count=1`, `go vet ./...`, and focused
`go test -race -tags webassets ./internal/httpapi ./internal/store/postgres ./internal/webui -count=1`
passed. Full `go test -race ./... -count=1` reproduced existing issue #35 in
`TestSessionObserverFailureStopsRuntime`; its process-stop checks were retained.
Migration 17 remains unapplied to the application schema. This evidence uses
synthetic fixtures and does not claim a real OAuth, provider or publication run.
