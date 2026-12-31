# GitHub login and local workspace onboarding

Issue #48 adds GitHub sign-in for **one owner on one local installation**, plus
persisted organization → project → public repository setup. It preserves the
project-scoped pairing option from [Web Inbox](web/inbox.md). Other workspace
screens still use labeled preview data. Team/cloud signup and other login
providers remain separate work.

## Register a separate OAuth App

Use a new application for go-agent-orchestrator; leave Courier's application,
secret and callback configuration unchanged.

1. Open [GitHub → Settings → Developer settings → OAuth Apps → New OAuth App](https://github.com/settings/applications/new).
2. Set **Application name** to `go-agent-orchestrator local`.
3. Set **Homepage URL** to `http://127.0.0.1:8080`.
4. Set **Authorization callback URL** to exactly
   `http://127.0.0.1:8080/v1/ui/auth/github/callback`.
5. Leave Device Flow disabled. Register the app, copy its Client ID and generate
   a Client Secret. Store them privately on your machine; never paste the secret
   into an issue, chat, browser form or repository file.

GitHub's current registration UI supports up to ten callback URLs. A separate
app is chosen for configuration/credential isolation from Courier, rather than
because of a one-callback limitation. The server in this slice deliberately uses
one fixed callback. Use **127.0.0.1**, not `localhost`, consistently so the
browser's flow cookie reaches the callback.

Token expiration can stay enabled. The server honors `expires_in`; after expiry
or provider revocation, use **Reconnect GitHub** on `/login`. Automatic refresh/background access is
not implemented, and refresh tokens are not retained. Do not disable expiration
just to accommodate this slice.

Official contracts:
[register an OAuth App](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/creating-an-oauth-app),
[authorization code, state and PKCE](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps),
[repository API](https://docs.github.com/en/rest/repos/repos#list-repositories-for-the-authenticated-user).
The implementation requests only `read:user`, rejects a token with expanded or
missing scopes, and does not request `user:email`, `repo`, `public_repo` or
`offline_access`. Login authority is separate from source/publisher authority.

## Private local configuration

The API reads only dedicated `GAO_*` credentials when `LOCAL_GITHUB_LOGIN=true`.
Ambient `OAUTH_GITHUB_CLIENT_ID/SECRET` from Courier are never consumed.

Create a private credential directory and a **new** encryption key in your own
terminal. The noclobber setting prevents replacing an existing key:

```sh
(umask 077
 mkdir -p "$HOME/.config/go-agent-orchestrator"
 set -C
 openssl rand -hex 32 > "$HOME/.config/go-agent-orchestrator/credential.key")
```

Keep this file on a persistent private volume in a future deployment. It must
be a regular, non-symlink file with no group/other permissions, containing a
64-character hexadecimal key. Do not regenerate it during restart: existing
credential/flow ciphertext depends on it. Key rotation and owner transfer need
a separate explicit procedure; this slice does not silently reset ownership.

Set these variables privately in the shell that runs the API (or in a private,
ignored environment file managed by you):

```sh
export DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable'
export API_AUTH_MODE=team
export LOCAL_UI_ORIGIN=http://127.0.0.1:8080
export LOCAL_GITHUB_LOGIN=true
export GAO_GITHUB_CLIENT_ID='<new-project-oauth-client-id>'
export GAO_GITHUB_CLIENT_SECRET='<new-project-oauth-client-secret>'
export GAO_CREDENTIAL_KEY_FILE="$HOME/.config/go-agent-orchestrator/credential.key"
```

The database URL above is the owner's local development connection, not a
production credential. Do not print the populated environment or source a file
from an untrusted location. Never use `VITE_*` variables for these secrets.
[configs/github-login.env.example](../configs/github-login.env.example) documents
the same variable names with synthetic placeholders.

## Run and claim the installation

Run from the repository root. Review the database target before migrating; the
normal command applies only pending tracked migrations in `agent_orchestrator`.
Migration 15 adds owner/login/onboarding records and a project display name;
it does not rewrite existing users, projects, policies, budgets or runs.

```sh
go run ./cmd/migrate
npm ci --prefix web
npm run build --prefix web
go run -tags webassets ./cmd/api
```

In a second terminal with the same `DATABASE_URL`, authorize the **first** owner:

```sh
go run ./cmd/owner-setup
```

The CLI prints a ten-minute, one-use setup code. Enter it at
[local sign-in](http://127.0.0.1:8080/login), then continue to GitHub consent.
A subsequent CLI issuance invalidates older setup codes. Once claimed, no
further setup code can be issued and only the same numeric GitHub user ID can
sign in. A changed GitHub login name does not create a new owner.

**If the database already contains users**, the CLI refuses automatic linking.
Review the existing user's UUID with trusted local administration and explicitly
choose it:

```sh
go run ./cmd/owner-setup --existing-user '<existing-owner-user-uuid>'
```

This is an intentional account-link action by the local operator. It preserves
the chosen user's subject, display name and existing memberships. Email is never
used to infer ownership. Selecting another account after installation claim is
not supported by a hidden reset endpoint.

## Use the Web flow

1. **Sign in** at `/login`. Only the setup code (first claim) is entered locally;
   GitHub handles GitHub credentials and consent.
2. **Workspace** at `/workspace`: choose an existing organization you administer or create a
   local one. It does not create a GitHub organization.
3. **Project:** choose/create a local project. New projects are disabled while
   unlinked. They start with a zero dispatch-unit budget; configure policy,
   worker/runtime and budget separately through trusted administration.
4. **Repository:** select an eligible public repository from paginated GitHub
   results and explicitly confirm. The server re-fetches it by numeric ID and
   rejects private, archived, disabled or malformed repositories. A project can
   have only one binding; the same repository cannot be bound twice within the
   same local organization. Rebinding requires a future explicit migration.
5. **Open project Inbox:** selects the active project for this browser session.
   Use **Active project** in the top bar, or **Switch project** to return to Workspace, to choose another linked project.
   Reloading preserves database records and the active session scope.
6. Configure a signed source/receiver and local forwarding using the
   [webhook runbook](public-webhooks.md) and [Inbox runbook](web/inbox.md).
   Linking a repository alone does not install a hook or import past issues.
   Review a received issue and explicitly create one queued task as before.

Creation requests use idempotency keys. If a response is uncertain, the form
keeps its original input/key for an explicit retry. Refresh the workspace to
reconcile before starting another creation. Reloading the page does not retain
an in-progress request key, so review the persisted list first.

Existing bootstrap projects can be linked only after verification of the same
canonical public GitHub URL. Their legacy external ID, target branch, policy,
quota and runs stay unchanged. An existing binding is never silently retargeted.

## Browser and credential boundaries

```mermaid
sequenceDiagram
    actor Owner
    participant CLI as Trusted local CLI
    participant Web as Local React UI
    participant API as Go loopback API
    participant GH as GitHub OAuth / REST
    participant DB as PostgreSQL
    CLI->>DB: Issue hashed first-owner setup code
    Owner->>Web: Enter code once, start sign-in
    Web->>API: POST start (exact Origin)
    API->>DB: State hash, browser binding, sealed PKCE verifier (5 min)
    API-->>Web: Official authorization URL + HttpOnly Lax flow cookie
    Web->>GH: Consent with state + S256 challenge, read:user
    GH->>API: Fixed callback, code + state
    API->>DB: Consume bound flow once before exchange
    API->>GH: Code + verifier + server client secret
    GH-->>API: Token + verified numeric user identity
    API->>DB: Claim/verify singleton owner; sealed token; hashed session
    API-->>Web: HttpOnly Strict session, clean redirect into Workspace Management
    Web->>API: CSRF-protected organization/project/repository operations
    API->>GH: Revalidate selected public repository ID
    API->>DB: Durable membership, binding and request receipt
    Web->>API: Select active project → scoped Inbox
```

- Fixed GitHub.com endpoints, bounded responses, deadlines and no credentialed
  redirect following. No configurable arbitrary provider host.
- Callback state and a separate HttpOnly Lax browser cookie are both required.
  Expiry/replay/denial and ambiguous exchanges require a fresh login attempt.
- Owner session cookie: HttpOnly, SameSite Strict, `/v1/ui`, one hour, hashed in
  PostgreSQL; logout revokes it. Explicit HTTP loopback only, so no `Secure`
  cookie flag here. Remote/TLS deployment needs a separate reviewed boundary.
- Exact local Host/Origin and CSRF checks protect mutations. The callback alone
  permits cross-site navigation after state/browser validation. No open return URL.
- Tokens and PKCE verifiers are AES-256-GCM sealed with separate purpose bindings.
  Neither provider token nor API bearer token reaches JavaScript, browser storage,
  logs or runner. The browser receives only the CSRF value and safe metadata.
- Browser sessions are not accepted by the private bearer API, approval or
  publication endpoints. Existing lead permission is checked again for Inbox.
- No automatic organization/repo creation, hook registration, private repo grant,
  provider refresh, model call, publication or merge is part of sign-in.

## Offline acceptance

Default unit tests do not require a provider, database or real credential.
Production endpoint URLs are fixed; tests replace only the HTTP transport.

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
npm ci --prefix web
npm run check --prefix web
```

Opt-in PostgreSQL API/security checks use a generated
`agent_orchestrator_test_github_ui_*` schema and clean it on success/failure:

```sh
TEST_CASE=github-ui-api \
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=postgres-db sh scripts/test-postgres.sh
```

Desktop/mobile acceptance builds Go's embedded assets and uses a controlled
GitHub transport plus intercepted consent navigation; all application requests
hit real Go/PostgreSQL. It never contacts GitHub or uses the registered OAuth App:

```sh
npm exec --prefix web -- playwright install chromium
TEST_CASE=github-ui \
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=postgres-db sh scripts/test-postgres.sh
```

A second run against PostgreSQL 19 uses its explicit host port/container in the
same commands. If the host port differs from the port inside Docker, set
`TEST_PG_DATABASE_URL` to the inside-container connection URL (usually port 5432);
`TEST_DATABASE_URL` remains the host URL used by Go. Fixtures never migrate/seed the application schema. Real consent/login
remains unverified until the owner configures the separate OAuth App and performs
sign-in. Offline acceptance is not evidence of live GitHub availability.

## Implementation check evidence

Local issue #48 checks use Go 1.27.5 and the pinned Web lockfile:

| Command / acceptance | Observed result |
| --- | --- |
| `npm ci --prefix web` | Passed using the local npm cache |
| `npm run check --prefix web` | Passed: format, lint, 24 unit tests, types and production build |
| `cd web && npm exec -- playwright test` | 12 passed; four opt-in browser fixtures skipped in the preview-only run |
| `TEST_CASE=github-ui ... sh scripts/test-postgres.sh` on PostgreSQL 16 and 19 | Migration/replay/checksum, offline OAuth/API security, explicit legacy-user linking and two desktop/mobile onboarding cases passed |
| `TEST_CASE=ui-api ... sh scripts/test-postgres.sh` | Existing project pairing/CSRF/session/Inbox security passed |
| `TEST_CASE=inbox ... sh scripts/test-postgres.sh` | Existing signed durable Inbox and task idempotency passed |
| `go test -race -tags webassets ./internal/auth ./internal/httpapi ./internal/integration/github ./internal/store/postgres ./internal/webui ./web -count=1` | Changed packages and embedded assets passed |
| `go test ./... -count=1` | Latest run passed; an earlier run reproduced #35 |
| `go test -race ./... -count=1` | Latest run failed at existing `TestSessionObserverFailureStopsRuntime` (#35); another run passed, so this is not a reliably green broad suite |
| `go vet ./...`, `go run ./cmd/owner-setup -h`, `sh -n scripts/test-postgres.sh`, `git diff --check` | Passed |

The new API cases additionally verify concurrent callback consumption,
state/browser/expiry/replay/denial, single-owner identity, private-repo denial,
concurrent idempotent organization creation, current authorization on request
replay, cross-organization/project rejection, preserved legacy identities and
project settings, zero initial dispatch budget, encrypted credentials, provider
expiry, role downgrade and logout. Signed ingress → owner session Inbox → one
queued task runs without a worker/model. Browser consent is intercepted and
provider HTTP is replaced by a controlled transport; application calls use the
actual Go server/PostgreSQL. Screenshots were inspected at desktop/mobile sizes.

#35, #42 and #45 remain open; none is claimed fixed by this change. The new Web
CI step is configured for offline PostgreSQL 19/browser acceptance but has not
run remotely for this unpushed branch. Live OAuth consent, application-schema
migration, source setup and model execution have not been performed here.

## Workspace Management navigation (issue #50)

The **Workspace** item in the left menu opens Workspace Management at
`/workspace` (moved from `/` in issue #112), containing the organization/project creation, selection and repository
connection flow. There is no separate Workspace setup menu entry. Login and
Inbox project switching point there. `/onboarding` remains a compatibility
redirect into `/workspace`, including the existing OAuth callback destination.

The former synthetic overview is available at `/preview`, linked from the
**Synthetic preview** menu item; it keeps its explicit preview labels. Workspace Management reads the
local session/API and never fills a missing session with sample organizations.
Future edit/delete capabilities belong in this same management screen, under a
separately scoped change with appropriate permissions and confirmation; this
navigation update adds no destructive operation.

Workspace Management also supports [editing local organization/project names](workspace-name-editing.md)
under issue #52 phase A. This requires pending tracked migration 16; OAuth settings
and repository bindings do not change.
