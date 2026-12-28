# Editing organization and project names

Issue #52 phase A adds display-name editing inside **Workspace → Workspace
Management**. Archive/restore, deletion, repository rebinding and GitHub resource
changes are not part of this slice.

## Use the Web UI

1. Sign in with the existing local GitHub owner session and open Workspace (`/`).
2. Select an organization, then choose **Edit organization**. For a project,
   select its organization and project, then choose **Edit project**.
3. The field starts with the current saved name. Change it and choose **Save
   name**, or **Cancel** to close without sending a mutation.
4. Wait for server confirmation and the refreshed workspace list. Selection
   remains attached to the same UUID, so the connected repository and Inbox
   project remain the same after a rename.

Names are trimmed in the browser and must contain 1–120 UTF-8 bytes, with no
control characters. The API requires already-trimmed input. Existing projects
with an empty legacy display name can be given a name; unlinked draft projects
can also be renamed without enabling them or granting dispatch budget.

## Conflicts and uncertain responses

Every loaded organization/project includes a `name_version`. Save uses the
version captured when the edit form opened. If another tab has already changed
the name, the API returns 409 and the UI blocks overwrite. Choose **Refresh
current names**, review the newer value, then start a new edit if still needed.
It never automatically replaces the current value with a stale draft.

If a response is lost or unavailable, the field/request key/version stay frozen.
**Retry same save** resends exactly that intent. **Refresh current names** reloads
current state and closes the form so it can be reviewed again. Refresh is not a
claim that an ambiguous save committed. Reloading/navigating away discards the
in-memory request key; review server state before submitting a new edit.

If the server confirmed the save but the subsequent refresh failed, the UI says
that the name was saved and offers refresh only. It does not send a second
mutation just to refresh the list. Success is never optimistic.

## Server contract

| Operation | Endpoint |
| --- | --- |
| Organization rename | `PATCH /v1/ui/workspace/organizations/{uuid}` |
| Project rename | `PATCH /v1/ui/workspace/projects/{uuid}` |
| Load current names/versions | Existing `GET /v1/ui/onboarding` |

Mutations require the local owner HttpOnly session, exact local Host/Origin,
`X-CSRF-Token` and `Idempotency-Key`. Project-scoped pairing and private API bearer
tokens do not grant access to these owner-session routes.

Example body (synthetic):

```json
{"name":"Personal tools","expected_version":0}
```

Successful response:

```json
{"id":"00000000-0000-0000-0000-000000000001","kind":"organization","name":"Personal tools","name_version":1,"changed_at":"2026-12-28T12:00:00Z"}
```

Unknown fields are rejected. Invalid/missing input returns 400; missing/revoked
sessions return 401; insufficient current authority returns 403. A stale version
or a request key reused with different input returns 409. Errors do not expose
provider credentials or raw database failures.

GORM 2 executes one transaction: verify installation owner, lock the resource,
check organization-admin membership (and current project lead for a project),
check any replay receipt, compare/update the name version, then insert the audit
receipt. Permission checks happen before returning an old receipt too. Project
membership changes serialize on the same project lock; organization membership
is held under a shared row lock for the mutation.

An identical accepted retry returns the original receipt/timestamp even if a
later edit now exists. The UI refreshes current state afterwards. A new valid
request increments `name_version`; the UI avoids submitting an unchanged name.

`workspace_name_changes` records actor UUID, organization/project/resource UUID,
before/after names, resulting version, request digest/key and database timestamp.
It is append-only through the service and also supplies immutable replay
receipts. An audit insert failure rolls back the name/version update. Audit
query/export UI and retention/purge procedures are future work; records stay in
the private application database.

Only `name` and `name_version` are updated. UUIDs, repository binding/target
branch, memberships, policy/approval/evidence snapshots, tasks/runs, quotas and
usage remain intact. A rename does not call GitHub, start a worker/model, change
approval authority or invalidate evidence that is bound to immutable IDs and
configuration digests.

## Migration and local run

Migration **16** adds `name_version` (initially zero for existing rows) and the
private `workspace_name_changes` audit/receipt table. Existing migration files
are unchanged. Apply pending versions once with the standard tracked migrator,
using the existing private configuration and reviewing the database target:

```sh
go run ./cmd/migrate
npm ci --prefix web
npm run build --prefix web
go run -tags webassets ./cmd/api
```

The application schema remains `agent_orchestrator`. Do not replay raw SQL into
it or run fixture tests there. Keep the same OAuth App, callback, credentials and
key file documented in [GitHub login](github-login.md). These test/implementation
steps do not apply migration 16 to the owner's application schema automatically.

## Verification

Unit/UI checks:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
npm run check --prefix web
```

API concurrency, permission/revocation, idempotency and forced audit-failure
rollback are opt-in against disposable PostgreSQL schemas:

```sh
TEST_CASE=names-api \
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=postgres-db sh scripts/test-postgres.sh
```

`TEST_CASE=github-ui` also runs this API matrix plus desktop/mobile browser
acceptance: fake GitHub sign-in → create/link → cancel/edit organization/project
names → competing two-tab edit/409 → refresh → Inbox → reload/reselect. The
provider transport/consent navigation are synthetic; application calls use real
Go/PostgreSQL. No real credential, GitHub write or model call is needed.

For a mapped PostgreSQL 19 port, use the host URL in `TEST_DATABASE_URL` and set
`TEST_PG_DATABASE_URL` to the port visible inside its container. All generated
`agent_orchestrator_test_*` schemas are cleaned by the script on success/failure.
Existing #35/#42/#45 remain separate; passing runs do not claim to fix them.

## Local check evidence

- `npm ci --prefix web --cache /private/tmp/go-agent-web-npm-cache --offline`
  and `npm run check --prefix web` passed (31 unit tests, lint, format, types/build).
- `TEST_CASE=github-ui ... sh scripts/test-postgres.sh` passed on PostgreSQL
  16.13 and 19.0: tracked migration 16 checks, OAuth/owner security, legacy-user
  linkage, rename API concurrency/replay/permission/rollback checks, and both
  desktop/mobile name-editing/two-tab conflict flows. The separate names API case
  also passed on PG16. Screenshots were inspected at both viewport sizes.
- `go test ./... -count=1` and `go vet ./...` passed. The full
  `go test -race ./... -count=1` failed at existing #35
  (`TestSessionObserverFailureStopsRuntime`, process-group stop unconfirmed).
  Provider/stop assertions and timeouts are unchanged. #42/#45 remain separate.
- No application-schema migration or real provider/model call was performed.
- Default desktop/mobile Playwright smoke: 14 passed, four opt-in cases skipped
  there; the two live offline-provider cases passed separately on each DB version.
- Focused race with embedded assets for httpapi/PostgreSQL/web boundary passed;
  legacy pairing/API security regression passed with migration 16.
- Cleanup audit: zero `agent_orchestrator_test_*` schemas on PG16/19; the temporary
  PG19 container was removed and the owner's PostgreSQL 16 remained running.
