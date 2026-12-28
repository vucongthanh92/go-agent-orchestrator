# Real local Issue Inbox — issue #44

The `/inbox` page connects to the local Go API and PostgreSQL after explicit
project-scoped browser pairing. Other workspace/task/run pages remain labeled
synthetic previews. This is an opt-in local intake bridge, not email/social
signup, organization/project onboarding, a cloud team service or a complete
arbitrary-repository coding workflow.

## Run locally

Use an existing enabled project and project-lead identity from the trusted
[identity setup](../../README.md#2-set-up-the-local-database-and-identity).
Keep the database connection in your private environment. Apply pending tracked
migrations normally once (13 adds Inbox; 14 adds local pairing/session tables):

```sh
go run ./cmd/migrate
cd web
npm ci
npm run build
cd ..
API_AUTH_MODE=team LOCAL_UI_ORIGIN=http://127.0.0.1:8080 \
  go run -tags webassets ./cmd/api
```

`DATABASE_URL` must be set for migration/API/CLI commands. No database or real
identity is created by the frontend. The `team` value selects the existing scoped
identity adapter; it does not require a team or enable remote multi-user access.

In another local terminal, issue a short-lived code for that project/lead:

```sh
go run ./cmd/ui-pair --project <project-uuid> --user <lead-user-uuid>
```

This command intentionally prints the new `pair_code` once to the trusted local
operator. Do not put its output in source, logs or screenshots. Open
`http://127.0.0.1:8080/inbox` and paste only that code. It expires in five minutes
and is consumed once. The browser session lasts at most one hour. Disconnect
revokes it server-side. Pair another project with a new code after disconnecting.

For Vite, use `LOCAL_UI_ORIGIN=http://127.0.0.1:5173` on the API and run
`npm run dev` in `web/`; its `/v1` proxy keeps browser requests same-origin. If
using a different port/hostname, configure that exact browser origin. Cloud,
remote origins and HTTPS hosting are not accepted by this local-only bridge.
The API remains loopback-bound. Keep the UI and `/v1/ui` out of the public webhook
proxy. Without `LOCAL_UI_ORIGIN`, the ordinary API returns 404 for these UI routes.
The database-free Go preview also shows an unavailable state rather than fake
connected data.

## Forward and review

Configure the receiver/source outside the browser using
[the signed webhook runbook](../public-webhooks.md). Start `cmd/webhook` and, for
GitHub development, use the pinned `gh webhook forward` with the matching
source's dedicated development secret. The page shows a command template, never
its actual secret. Jira uses its separately supported signed Cloud contract;
GitHub CLI does not forward Jira events.

1. Pair the browser; verify displayed organization, repository and owner.
2. Inspect source enablement, verified delivery count and last receipt. These
   are persisted facts, **not** a heartbeat or proof the forwarder is running.
3. Refresh the Inbox and select a request. Provider content is inert text; no
   Markdown/HTML/script execution. The original source opens separately.
4. Enter the immutable base SHA, review the accepted source/project/base and
   check the confirmation. Only then select **Create queued task**.
5. Refresh/reload to see the linked task/run and actual initial-run state. Later
   issue changes do not mutate the accepted intake. This page has no approve,
   publish, model-run or process-control capability.

A changed/ambiguous source revision blocks intake. A network/503 result is
unconfirmed, not success: refresh first to reconcile a committed link. If a retry
is needed, the mounted page retains the same operation key and frozen input;
there are no automatic mutation retries. A reload discards pending local intent,
then re-reads the link. Server-side one-item/one-task enforcement still prevents
duplicates if a new key is used; no follow-up-task creation is implemented.

Worker execution still follows the existing fixture-only scope. Pairing/receipt
never starts a worker/model, grants provider credentials, or authorizes later
publication. Creating an intake does not make arbitrary repository coding ready.

## Session boundary

- Trusted CLI issues high-entropy pairing codes; only digests are stored. The
  browser uses an uncontrolled password field, clears it immediately and does
  not store it in React state, localStorage or sessionStorage.
- The opaque session goes only into a host-only HttpOnly, SameSite=Strict cookie
  scoped to `/v1/ui`. It is not returned as JSON or accepted by bearer API routes.
  Cookie transport is HTTP only for this explicit loopback development mode;
  this is not production/remote authentication or a Secure-cookie deployment.
- State changes require the exact configured Origin and session-specific CSRF
  header. Host checks reject non-loopback/userinfo hosts; cross-site fetches are
  rejected. No CORS relaxation. Responses are `no-store`.
- The server derives project/user scope from the session, not URL/query/body.
  Enabled-project and current project-lead grants are rechecked. Task creation
  revalidates membership transactionally under the existing project lock.
- Allowed browser operations are session check/pair/disconnect, source metadata,
  Inbox read and explicit ordinary task intake. No role/provider assignment,
  arbitrary command, approval or publisher grant is exposed by pairing.
- Pairing and session records expire but are not automatically pruned in this
  slice; retention/administrative revoke-all belong to later operating work.

## Checks

From the root, with the existing local test database:

```sh
TEST_CASE=ui-api TEST_DATABASE_URL='your-loopback-test-connection' \
  TEST_PG_CONTAINER=postgres-db sh scripts/test-postgres.sh

TEST_CASE=ui TEST_DATABASE_URL='your-loopback-test-connection' \
  TEST_PG_CONTAINER=postgres-db sh scripts/test-postgres.sh
```

`ui-api` verifies migration replay/guards and HTTP security without Node/browser.
`ui` builds the UI and runs the same PostgreSQL checks plus real desktop/mobile
Chromium against Go embedded assets. Install Playwright Chromium first; set
`PLAYWRIGHT_BROWSERS_PATH` if using a task-owned browser cache. Both use disposable
`agent_orchestrator_test_*` schemas and drop them on success/failure. Neither
uses real GitHub/model calls. The separate authorized gh-forward smoke already
verified real GitHub transport with fixture #46; it is not repeated by these tests.

The standard browser suite uses the database-free preview, checks unavailable
Inbox behavior, and skips the two live cases unless the integration harness
provides private pairing setup. Live tests disable traces and redact pairing
codes from failure output. Screenshots are taken only after pairing/code removal.

Observed checks for this slice:

- `npm run check`: 19 unit tests plus format/lint/typecheck/build passed.
- PostgreSQL 16 paired desktop/mobile flow passed; PostgreSQL 19 final flow also
  passed, including project isolation, expiry, code replay/concurrency, CSRF,
  logout and privilege downgrade. No model operation recorded.
- `go test ./... -count=1`: failed at existing #35 observer stop proof.
- `go test -race ./... -count=1` and `go vet ./...`: passed on the latest UI run.
  #35/#42/#45 remain unresolved; no provider test/timeout was weakened.
- Desktop/mobile screenshots inspected; no horizontal overflow. Integration
  services/schema/container cleanup is recorded in the issue/PR evidence.

## GitHub owner session

Issue #48 adds [GitHub sign-in and workspace setup](../github-login.md).
After setup, the owner selects a linked project to use the same Inbox without
a pairing code; Switch project returns to onboarding. Pairing remains supported.
No new approval/publication grants are added by either session type.

The **Switch project** link opens **Workspace → Workspace Management** at `/`.
Legacy `/onboarding` links redirect there; setup is no longer a separate sidebar item.
