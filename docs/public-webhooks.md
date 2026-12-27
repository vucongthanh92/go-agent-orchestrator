# Public webhook intake — issue #44

The owner requested public webhook support now, while retaining the single-owner
local product direction. This foundation receives GitHub Issues and explicitly
signed Jira Cloud admin webhooks. It does not implement browser login, connector
registration, a public domain/tunnel, or the complete local appliance.

## Boundaries

```mermaid
flowchart LR
    Provider[GitHub / Jira Cloud] --> Edge[Public HTTPS reverse proxy]
    Edge --> Receiver[cmd/webhook: signed routes only]
    Receiver --> DB[(Private PostgreSQL)]
    DB --> Inbox[Private Inbox API]
    Owner[Authenticated owner] --> Inbox
    Inbox --> Task[Explicit Create task with accepted revision]
    Task --> Gates[Existing worker and approval gates]
    Sync[Later pull / reconciliation] -.-> DB
```

Keep the management API/UI on its private loopback boundary. `cmd/webhook` has a
separate listener, default `127.0.0.1:8082`. It exposes only
`POST /webhooks/{github|jira}/{source_id}` and an upstream `/healthz`. It never
mounts account, approval, publication, model or task-management handlers. The
reference edge forwards only webhook paths; it does not expose `/healthz`.
The existing API's `/v1/integrations/github/webhook` remains an opt-in legacy
label-to-task fixture route. Do not publish that management API as the new edge.

For a local installation, HTTPS must reach the receiver through an explicitly
configured reverse proxy/tunnel. No tunnel is opened automatically. A future
remote relay would need a separate durable/authorized forwarding protocol; no
cloud relay is shipped here. Public provider delivery to an actual domain has
not been tested in this slice.

## Implemented acceptance path

1. A trusted private config binds source UUID to internal project/owner, provider
   origin and immutable external repository/Jira project ID. Startup requires an
   existing enabled project and project-lead membership. It cannot silently
   rebind a source ID to another project/account.
2. Verify the exact body signature before JSON interpretation. Accept only JSON,
   a bounded body and one delivery/signature header. Secrets are private files,
   at least 32 bytes, unique per configured source, excluded from DB/API/logs.
3. Normalize supported events with stable issue IDs and bounded inert text.
   Repository/Jira project identity must match the configured source. URLs are
   derived from the approved origin, not taken from arbitrary payload URLs.
4. Commit `(source_id,delivery_id)` plus body/event digest and normalized revision
   atomically, under a project/source lock. A duplicate returns success; reusing
   a delivery ID with different bytes/type returns 409. Restart retains dedup.
   No task, run, quota reservation or model call is created by receipt.
5. Ignore older revisions for the current head while retaining their snapshots.
   Different contents at equal provider timestamps mark `needs_sync`; task
   creation is blocked until a newer unambiguous revision/reconciliation.
6. The private API requires existing scoped credentials. It lists Inbox entries
   and accepts an exact revision plus explicit task configuration/idempotency
   key. Concurrent conversions create one task. Source title/body are copied
   into the intake; later source changes cannot mutate that task or its gates.

The first implementation performs bounded normalization and a short DB
transaction synchronously, with a 3-second DB deadline, before returning 202.
It does no external fetch or model work. This is a durable receipt, not an
in-memory queue or acknowledgement before persistence. The receiver caps active
requests at eight; the edge must also enforce body/rate/connection limits.
Busy traffic receives 429; unavailable/revoked source persistence receives 503.
Provider retries and an eventual pull reconciler remain necessary for failures.

## Provider contracts

| Provider mode | Verification and identity | Scope |
| --- | --- | --- |
| GitHub.com repository webhook | `X-Hub-Signature-256: sha256=...`, `X-GitHub-Delivery`, repository numeric ID | `issues` lifecycle actions implemented by the normalizer; `ping` acknowledged; PR-shaped payloads rejected |
| Jira Cloud admin/other-integration webhook with configured secret | `X-Hub-Signature: sha256=...`, `X-Atlassian-Webhook-Identifier`, Jira project ID scoped by source/site | `jira:issue_created`, `jira:issue_updated`; string descriptions or inert ADF JSON text |

Jira OAuth 2.0 dynamically registered webhooks use a distinct bearer/JWT
authentication contract and are **not** accepted by this HMAC adapter. Connect,
Forge, Jira Data Center, GitHub Enterprise, deletion/tombstone handling,
attachments/comments, polling and webhook registration/renewal are pending.
Configure subscriptions only for the supported issue events. Unsupported valid
events may be acknowledged without an Inbox mutation; they do not authorize
work. ADF is stored as text, not a rich-text renderer.

Current normalized limits are 256 bytes for title, 64 KiB for description and
1 MiB for incoming JSON. Invalid/oversized payloads are rejected, not silently
truncated. No raw provider payload, signature, access token or sender profile is
stored in the delivery table. Source contents remain private application data;
retention/cleanup controls and a delivery-status UI are future operating work.

## Local setup

First use the existing [database and identity setup](../README.md#2-set-up-the-local-database-and-identity).
Source configuration does not create users, projects, policies or OAuth grants.
Apply pending tracked migrations normally, once, including version 13:

```sh
DATABASE_URL='your-application-connection' go run ./cmd/migrate
```

Never apply raw migrations repeatedly to `agent_orchestrator`. This change was
validated only in disposable test schemas; it has not migrated the owner's
application database.

Copy `configs/webhook-sources.example.json` outside the repository. Replace every
fixture ID/origin with your real source/project/owner binding. Use a fresh UUID
per source and the external numeric repository/project ID, not its display name.
Create a different high-entropy secret file for each source. Both config and
secret files must be absolute paths, regular files with no group/other access
(for example `chmod 600`), not final-path symlinks. The config references secret
paths; no secrets belong in the image or example JSON. Restart loads changed
secrets; coordinate rotation with the provider. Previous-key grace is not yet
implemented. Removing a source from config removes its route on restart.

```sh
DATABASE_URL='your-application-connection' go run ./cmd/webhook \
  -config /absolute/private/webhook-sources.json \
  -listen 127.0.0.1:8082
```

Do not point a public proxy at port 8080. The reference
`deployments/webhook-proxy.nginx.example.conf` forwards only webhook paths to
8082, includes body/rate/time bounds and uses operator-provided TLS certificates.
It is not an installed/tested Nginx deployment: Nginx is unavailable in this
session. Review topology and validate with `nginx -t` in the target environment.
Loopback upstream assumes proxy and receiver share the host/network namespace;
container networking and supervision belong to the later appliance slice.

Configure provider callbacks to
`https://your-approved-webhook-domain/webhooks/github/<source_id>` or
`.../webhooks/jira/<source_id>`, using the corresponding shared secret. No
provider webhook/account or network exposure is configured by running unit tests.
Do not log request bodies or authorization/signature headers at the edge.

## Private Inbox API

Use `API_AUTH_MODE=team` with the existing scoped bearer credential for now. The
name refers to the current authentication adapter, not a requirement for multiple
human users. A browser session/onboarding adapter is a subsequent slice.

| Request | Behavior |
| --- | --- |
| `GET /v1/projects/{project_id}/inbox?before={cursor}` | At most 50 project-scoped entries and `next_cursor`; ID-based keyset ordering |
| `POST /v1/projects/{project_id}/inbox/{item_id}/tasks` | Requires `Idempotency-Key`, exact `accepted_revision`, and `task` configuration |

Example conversion body (all references are placeholders):

```json
{
  "accepted_revision": "64-character-revision-returned-by-Inbox",
  "task": {
    "base_sha": "immutable-repository-commit-sha"
  }
}
```

Actual revisions must be 64 hexadecimal characters; base SHA must pass the
existing immutable-SHA contract. `task` can carry an approved runtime, fixture
and role assignments under existing intake rules, but not title/description:
those come from the accepted source. A task remains bound to one source revision.
A repeated identical request returns the original receipt; different revision,
configuration or key for an already-linked item conflicts. Explicit follow-up
tasks per item are later work. Existing worker execution remains fixture-only;
importing a real ticket does not implement arbitrary-repository coding.

## Reproduce integration acceptance

```sh
TEST_CASE=inbox \
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=postgres-db \
sh scripts/test-postgres.sh
```

This verifies tracked migration replay/concurrent application/checksum guards and
signed HTTP → PostgreSQL Inbox → explicit task conversion. The script cleans
`agent_orchestrator_test_*` schemas on success/failure. No provider or model is
called. The full-flow test exercises restart dedup, changed-delivery conflict,
same-time ambiguity, stale updates, Jira normalization, no automatic execution,
concurrent conversion, project authorization, disabled sources and immutable
accepted content.

Official contracts reviewed:
[GitHub signatures](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries),
[GitHub delivery practices](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks),
[Jira Cloud registration, signatures and delivery semantics](https://developer.atlassian.com/cloud/jira/platform/webhooks/).

## Offline validation record before gh-forward acceptance

Branch `issue/44/local-owner-onboarding`, based on merged PR #43 (`01b39ac`).
Go commands used the existing temporary module/build caches.

| Check | Observed result |
| --- | --- |
| `TEST_CASE=inbox ... sh scripts/test-postgres.sh` | Passed on PostgreSQL 16 and 19.0, including migration concurrency/replay/checksum guards and the durable HTTP/Inbox/task flow. |
| `go test ./... -count=1` | Earlier run passed; final broad run failed at #35 plus two fixture deadline observations now tracked in #45. Not a reliably green suite. |
| `go test -race ./... -count=1` | Final run passed; no fix for #35/#42/#45 is claimed. |
| `go vet ./...`, shell syntax and `git diff --check` | Passed. |
| Focused native/private-home and OpenCode text-contract tests, `-count=3` each | Passed sequential follow-ups; these do not resolve the broad-run deadline observations. |
| `go run ./cmd/webhook -h` | Passed; command built and exposed its expected flags. Actual HTTP acceptance used loopback test servers, not an internet-facing deployment. |
| Preview UI check / Playwright from the initial #44 slice | 16 unit tests and 10 desktop/mobile cases passed; frontend remains synthetic. |

All provider tests use controlled offline fixtures. No live ticket/model call,
provider registration, public tunnel/domain, account configuration, push or PR
was performed. PostgreSQL 19 ran in an ephemeral tmpfs container and was stopped;
both databases had zero remaining `agent_orchestrator_test_*` schemas after
cleanup. The application schema was not migrated or modified by these checks.

The new Inbox test also rejects a tampered stored snapshot under its old digest.
No frozen workflow acceptance or runtime stop assertion was weakened. Nginx/TLS
configuration remains a reference requiring target-environment validation.


## Authorized GitHub CLI forwarding acceptance

The owner authorized live repository forwarding and a synthetic GitHub issue test
for #44, with no model calls. Official `cli/gh-webhook` **v0.2.0** was installed
and pinned. Repo webhook administration was available; no auth scopes were
refreshed. No existing hooks were replaced (before/after hook lists were empty).

For local development, the path is:

```text
GitHub repository issues → gh webhook forward → loopback signed receiver
  → PostgreSQL Inbox → explicit private API conversion → one QUEUED task
```

No cloud deployment, public DNS, TLS proxy or inbound port was needed for this
smoke. The extension creates a development repository hook and forwards over its
GitHub connection. GitHub documents this facility for development/testing only,
with one forwarding session per repo/org; it is not a supported production
transport, a durable backfill system, a Jira forwarder or GitHub App webhook
forwarding. Keep the public ingress contract and later pull reconciliation.

Install the tested extension explicitly when needed:

```sh
gh extension install cli/gh-webhook --pin v0.2.0
```

`--secret` is required to match the receiver's source secret. The extension takes
it through argv; the automated smoke generates a fresh disposable test-only
secret in memory, never a production credential. It always supplies `--url` so
payloads are not printed to stdout. Forwarding belongs to the trusted control
plane, never the coding runner. Shared-secret checks are not disabled for local
forwarding.

The opt-in test `TestGitHubForwardSmoke` starts real loopback HTTP servers with
`NewIngress` and `NewTeam` over a separately migrated disposable schema. This
exercises the actual receiver/private API handlers; it does not claim that a
standalone API service or the future appliance was deployed. The test registers
one development hook, creates one synthetic issue, waits for the signed remote
delivery, replays it locally and explicitly creates a task twice with one key.
Cleanup stops the forwarder, removes only its own hook if it remains, closes its
fixture issue and drops only its generated test schema.

Run only with explicit authorization for these repository mutations:

```sh
GH_FORWARD_SMOKE=1 GH_FORWARD_SMOKE_REPO=vucongthanh92/go-agent-orchestrator GH_FORWARD_SMOKE_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' GH_FORWARD_SMOKE_EVIDENCE=/private/tmp/gao-44-gh-forward-evidence.json go test -race ./internal/httpapi -run '^TestGitHubForwardSmoke$' -count=1 -v
```

Use inline opt-in variables, not a globally enabled test environment. The helper
restricts its target to this explicitly selected repository and a loopback test
DB without a schema override. Default unit/CI runs skip it and do not create
hooks/issues or call external APIs. A pre-existing CLI development hook blocks
the smoke rather than being overwritten. A lost issue-create response is
reconciled by a unique fixture title before any continuation; no blind create
retry. Cleanup failures fail the test and must be reconciled before another run.

Observed result: **passed under `-race`**, using
[fixture issue #46](https://github.com/vucongthanh92/go-agent-orchestrator/issues/46)
(now closed).

- Actual forwarded issue delivery: **202**, signature verified on exact bytes.
- Unsigned and tampered payloads: **401**; private API path on ingress: **404**.
- Tasks before explicit conversion: **0**. Conversion created one **QUEUED** task;
  the same key returned the same task/run receipt.
- Real signed redelivery was accepted without duplicate work. No worker was
  started/claimed a run; no live runtime/model operation was recorded or invoked.
- Forwarder process group stopped, fixture hook removed, fixture issue closed,
  temporary schema dropped. Independent audit found no repo hooks or remaining
  project test schemas afterward. The extension remains installed; there is no
  always-running forwarder or retained smoke task/database after cleanup.
- No provider credentials, webhook secret, local bearer token or raw payload was
  written to logs/evidence. The private evidence JSON contains only identifiers,
  status codes and cleanup results.

Reference: [GitHub CLI webhook forwarding](https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/using-the-github-cli-to-forward-webhooks-for-testing)
and [pinned forwarding implementation](https://github.com/cli/gh-webhook/blob/v0.2.0/webhook/forward.go).

Post-smoke repository checks (live opt-in explicitly disabled):

- `go test ./... -count=1`: failed at existing
  `TestSessionObserverFailureStopsRuntime`, unconfirmed OpenCode stop (#35).
- `go test -race ./... -count=1`: failed at `TestRunCancelsProcessGroup`, also
  unconfirmed OpenCode stop; recorded with the unresolved #35 stop-proof scope.
  No provider cancellation code/assertion was changed in #44.
- Focused `go test -race ./internal/httpapi -count=1`, `go vet ./...` and
  `git diff --check`: passed. The authorized live smoke itself passed under race.
- Helper review added paginated hook inspection, explicit failure on unconfirmed
  cleanup inspection and matching captured deliveries to the fixture issue.
  These safeguards were compile/vet/focused-default checked without creating a
  second remote fixture; the successful live evidence above is from the initial
  run. Full unit/race suites are not declared green; #42/#45 also remain open.

## Browser Inbox addition

The owner approved the real `/inbox` UI with a one-time local pairing bridge.
Migration 14 adds project-scoped pairing/session records; `cmd/ui-pair` issues
short-lived codes. No API/provider token or publish grant reaches the browser.
Source cards show persisted receipt metadata and terminal setup, not invented
process liveness. See [local UI setup and acceptance](web/inbox.md). Social login,
organization/project onboarding and forwarding process control remain pending.
