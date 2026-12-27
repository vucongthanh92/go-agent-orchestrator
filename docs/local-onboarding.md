# Local owner onboarding and external work intake — issue #44

## Product direction

The initial product serves one human owner on one local machine. That owner can
manage multiple organizations, projects, repository connections and AI agents.
Team invitations, member switching, remote multi-user hosting and cloud operation
are later work. Preserve backend project/org authorization boundaries so that
local convenience does not grant cross-project credential access.

The Web UI must obtain the current identity from the backend session. There is
no member selector and no `user` query parameter that changes identity. Until
real authentication is implemented, the existing preview uses one fixed,
explicitly synthetic owner. Fixture tasks, assignees and reviewers are example
data, not shipped team-account management. No working sign-up is claimed here.

## Intended first-run flow

```mermaid
flowchart TD
    Start[Open local Web UI] --> Auth[Sign up or sign in]
    Auth --> Identity[Resolve one internal user identity]
    Identity --> Workspace[Set up local workspace]
    Workspace --> Org[Create organization]
    Org --> Project[Create project]
    Project --> Repo[Connect and select repository]
    Repo --> Source[Connect issue source and import requests]
    Source --> Inbox[Review imported request]
    Inbox --> Task[Create task and assign agent roles]
    Task --> Gates[Plan and frozen-test approvals]
    Gates --> Run[Isolated execution and independent verification]
    Run --> Publish[Owner authorizes draft PR publication]
```

Manual tasks remain available without an external issue. A project can be set
up before its connection is ready, with a resumable incomplete setup state.
Reloading/restarting must not duplicate workspace, organization or project rows.
An organization here is a local management scope; creating it does not create
or grant membership in a GitHub organization. An internal project is similarly
separate from a GitHub repository or a Jira project.

Local workspace is the installation's management context, not a new distributed
service. Start with one workspace per installation and explicit project/org
ownership. Do not remove existing identities, membership data or tracked
migrations to implement this onboarding flow.

## Identity and credentials

Desired sign-in methods: email, GitHub, GitLab and Google. Gmail is covered by
Google sign-in; it does not need a separate provider. Email sign-up needs an
explicit verification/recovery design (Courier has a password/email-verification
flow); the exact email method and delivery configuration remain an implementation
decision. No mail is sent or provider application registered by this document.

Use a stable internal user ID with separate provider identities. Provider subject
and issuer identify the external account; email is a profile/verification claim,
not a universal account key. Linking another provider requires an authenticated,
explicit linking operation, not automatic merging by matching email. One login
may own multiple organization/project connections belonging to different external
accounts. Login via Google must not prevent connecting GitHub repositories.

Browser login sessions belong to Go: HttpOnly cookies, appropriate SameSite,
expiry/revocation, CSRF/origin checks and fixed validated callback/return targets.
Never place provider access/refresh tokens in React state, URL query strings,
localStorage, fixture data or API responses. OAuth callback codes are short-lived
and consumed server-side; scrub them from subsequent navigation. Use state and
PKCE where supported, and OIDC issuer/audience/nonce validation where applicable.
Configure cookie/redirect behavior explicitly for loopback development versus TLS
hosting; do not silently reuse production cookie assumptions on local HTTP.

A distributed Docker image is not a safe place for a provider client secret.
Select and verify provider-specific registration/client type and loopback
callback behavior before implementing each provider. Keep installation-specific
settings private; a future hosted auth broker would be a separate cloud decision.
External login initially requires connectivity; local session/recovery behavior
must be tested independently rather than promising fully offline registration.
First-owner setup must be claimed atomically and protected by a one-time
installation setup credential, with documented recovery instead of open signup
letting another local browser take ownership.

Authentication, source read access and GitHub publish access are separate grants.
A connected read-only issue source cannot publish. An AI provider credential
cannot read tickets. The Go Publisher still requires explicit owner approval and
scoped write authority; runner containers do not receive those grants.

## Courier reference study

Read-only inspection of the local `courier-prj` workspace found:

- `courier-user-svc/internal/domain/entities/identity.go`: separate user/provider
  identity, provider UID and credential fields excluded from JSON.
- `courier-user-svc/internal/domain/interfaces/oauth.go`: small provider verification
  interfaces, with separate authorization-code exchange capabilities.
- `courier-user-svc/internal/usecase/identity/identity_uc.go`: provider verification,
  provider-UID lookup and identity/user creation paths.
- `courier-common/docs/sso-login-flow.md`: authorization-code/PKCE flow, cookie
  session, explicit provider callbacks and logout/revocation design.

These are patterns to adapt, not proof of this project's implementation or an
audit of Courier. Do not copy its email-based linking behavior without the
explicit linking policy above. The local modular monolith needs no separate SSO
microservice, Kafka, gateway or cross-application token exchange. No Courier
source, credentials, account configuration or database data was copied.

## External request intake

Keep a provider-neutral boundary for GitHub Issues and Jira tickets. The owner
revised the order: design and implement public webhook intake now, with pull/sync
as subsequent reconciliation for missed events. Public HTTPS terminates at a
webhook-only edge; a dedicated receiver validates source signatures and commits
Inbox revisions before acknowledgement. UI/API/database stay private. For local
operation, the edge needs an explicitly configured reverse proxy/tunnel or future
relay; no public endpoint is automatically opened by the application.

The first ingress implementation is documented in [public webhooks](public-webhooks.md).
The older label-to-task fixture webhook remains separate and must not be exposed
through the new edge. No webhook arrival authorizes a model call or publication.

Data concepts (the source, delivery and Inbox subset now has a tracked migration):

| Concept | Responsibility |
| --- | --- |
| Provider identity | Authentication subject linked to an internal user |
| Connection | Owner/org-scoped external account, server origin and credential reference |
| Repository binding | Internal project to immutable external repository identity and allowed branch policy |
| Issue source | Connection plus repository/Jira project/query filter and sync cursor |
| External work item | Stable external ID, display key/URL, source revision and sanitized content snapshot |
| Task source link | Explicit mapping from imported item to internal project/task and accepted source revision |

Jira source and code repository may be different services. Do not encode a
GitHub repository assumption into the task domain. Use opaque server-issued
connection IDs, not model-provided endpoints. Validate configured origins and
redirects; credentials may be sent only to their approved origin. GitLab sign-in
does not imply GitLab Issues intake is included in the first connector slice.

Import requirements:

1. Persist stable IDs scoped by provider origin/connection and external container,
   not only a mutable `owner/repo`, ticket display key, email or title. Map to
   the explicit internal project and retain the original source URL.
2. Upsert imports, paginate and persist cursors only after successful durable
   writes. Honor rate limits/backoff and conditional requests where supported;
   reconnect/restart/manual refresh must not create duplicates.
3. For GitHub, filter PR-shaped records from Issues responses. Keep closed,
   reopened, renamed/moved and access-revoked states visible; denied access must
   not be interpreted as a deleted ticket or a successful empty refresh.
4. The owner reviews title/body, target project/repo and scope before creating a
   task. Make repeated creation idempotent for the same item/project. A future
   follow-up task requires an explicit distinct creation operation.
5. Task creation stores an immutable accepted source snapshot. Later ticket edits
   create a new Inbox revision; they cannot rewrite a running task, approvals,
   frozen tests or commands. External text/Markdown remains untrusted data.
6. Pull-only import does not comment, close, assign or update the external issue.
   Any later status synchronization/write-back is a separate explicit capability
   with its own operation journal, authorization and reconciliation.

For Jira, initial research covers Jira Cloud OAuth 2.0 (3LO), project/JQL search
and webhook constraints. Jira Data Center needs a separately verified contract;
the deployment type has not been selected. Do not invent a shared endpoint/auth
contract for the two products.

## Delivery slices and acceptance

1. **Current #44:** remove persona switching, ignore legacy `user` URL parameters,
   retain project filtering/unavailable-scope behavior, and document this plan.
   Test the fixed preview owner on desktop/mobile with no API/provider calls.
2. **Local identity and onboarding:** real login/session and first-owner setup;
   organization/project CRUD; resumable setup. Start with GitHub login as a
   proposed first social provider, then add verified email/Google/GitLab slices.
   Test duplicate callbacks, session expiry/revocation, link collisions, setup
   races and cross-project access. The provider order is a proposal.
3. **Public webhook and GitHub connection/Inbox:** signed GitHub and Jira Cloud
   shared-secret reception now; later browser repository selection, pull pagination,
   PR exclusion, deduplication/restart/revocation, explicit idempotent task creation
   and immutable source revision. Use mocked provider contracts before authorized
   real account acceptance; no issue import should start a paid model call.
4. **Jira connector:** confirm Cloud/Data Center, account grant and project/query
   selection; reuse Inbox/task link contracts. Test stable IDs, revision changes,
   permissions and rate limits without weakening authorization.
5. **Real execution and appliance:** converge with the actual-repository workflow,
   address #35/#42, wire owner approvals/usage into the UI and package the local
   application/database/static Web assets with persistence and recovery checks.
6. **Later cloud/team:** invitations, team administration, managed hosting and
   hosted callback operations; reuse backend membership boundaries. Public webhook
   ingress is already designed for the local-owner product.

Onboarding does not unblock arbitrary-repository execution by itself. The
synthetic-only workflow/native runtime limitations in
[assigned worker](assigned-worker.md) still apply.

## Official research references

- [GitHub OAuth authorization and loopback redirects](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps)
- [Google OIDC identity claims](https://developers.google.com/identity/openid-connect/openid-connect)
- [Google desktop OAuth and client-specific loopback handling](https://developers.google.com/identity/protocols/oauth2/native-app)
- [GitLab OAuth and authorization code with PKCE](https://docs.gitlab.com/api/oauth2/)
- [GitHub Issues API, including PR records](https://docs.github.com/en/rest/issues/issues)
- [GitHub pagination and conditional requests](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)
- [Jira Cloud OAuth 2.0 (3LO)](https://developer.atlassian.com/cloud/jira/platform/oauth-2-3lo-apps/)
- [Jira Cloud webhook contracts](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-webhooks/)

Provider contracts must be rechecked against the selected registration/runtime at
implementation time. This design records research, not a successful OAuth login
or live source-import test.

## Historical preview-only validation (before ingress implementation)

Branch `issue/44/local-owner-onboarding`, based on merged PR #43 (`01b39ac`):

- `npm ci --offline --no-audit --cache /private/tmp/go-agent-web-npm-cache`: passed.
- `npm run check`: passed (format/lint, 16 unit tests, TypeScript and Vite build).
- `npm run test:e2e`: passed, 10 desktop/mobile Chromium cases using the actual
  Go embedded preview server. Requests remain local; no API/provider calls.
  The former switched-member role assertion now checks the fixed owner's Lead
  role; task/project isolation, disabled real approvals and URL tampering are
  still tested. Desktop task-detail screenshot inspected.
- `go test ./... -count=1`, `go test -race ./... -count=1`, `go vet ./...`:
  passed on this run with the existing temporary Go caches. This UI-only work
  does not fix or close intermittent #35 or the quota observation #42.
- `git diff --check`: passed. No Go source/dependency, application schema,
  credential or account configuration changed. No push or PR in this slice.

The temporary Go browser-test server stopped after testing. Existing preview
processes belonging to earlier work were left untouched.

## Public ingress implementation update

Issue #44 now includes `cmd/webhook`, signed GitHub/Jira Cloud normalization,
tracked migration 13, durable Inbox revisions and a private task-conversion API.
Source registration currently uses trusted installation configuration and an
existing project-lead identity. Browser login and organization/project onboarding
are still pending. See [commands, acceptance and limits](public-webhooks.md).

### GitHub local forwarding verified

The owner subsequently authorized `gh-webhook` installation and live forwarding
for this repo. A real synthetic issue passed signature verification, entered the
local PostgreSQL Inbox and converted idempotently into one queued task. No
worker/model was started. Hook, issue and temporary schema were cleaned. See
[the forwarding runbook and evidence](public-webhooks.md#authorized-github-cli-forwarding-acceptance).

### Paired local Web Inbox

The owner selected a real Inbox with a one-time local pairing bridge. `/inbox`
now reads source/receipt/request data and explicitly creates ordinary queued
tasks through a scoped HttpOnly session. Migration 14 and `cmd/ui-pair` support
this opt-in loopback path; it does not implement full signup/social login or
organization/project creation. See [the browser setup and acceptance](web/inbox.md).
