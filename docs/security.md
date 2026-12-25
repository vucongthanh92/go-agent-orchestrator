# Security, governance and operations

## 1. Threat model

The repository, issue body, model response, dependencies, executable tests, generated patches and tool outputs may be malicious or mistaken. A container is not automatically a sufficient sandbox, especially with privileged mounts or network access. Treat planner/developer/reviewer output as untrusted structured data; enforce authority outside the model.

| Threat | Mandatory control |
|---|---|
| Prompt injection in issue/code | no instruction can change system policy, access secrets, approve, publish or alter scope; hard authorization gates |
| Malicious paths/symlinks | canonicalize paths, disallow outside workspace, reject unexpected edits/secret files; verify diff and snapshot |
| Untrusted executable tests | same sandbox/resource/network restrictions as developer; curated argv, not interpolated shell |
| Acceptance test weakening | immutable approved test bundle verified before/after, actual independent exit codes, evidence bound to candidate |
| Credential exfiltration | read-only checkout via trusted process, short-lived scoped credentials, no publisher/production secrets in runner, egress deny-by-default |
| Runtime runaway | CPU/memory/pids/disk/time/call limits; interrupt and actual teardown, quarantine on uncertainty |
| Quota bypass/concurrency race | atomic reservation and dedup, per-user/project/global limits, conservative estimates, idempotent settlement |
| Stale approvals / duplicate publish | bind approval to digests; reverify changed heads, durable operations + reconciliation, protected main |
| Cross-project data leaks | RBAC + scoped DB queries + private artifact ACL; distinct workspaces, no shared writable cache |
| Untrusted dependencies | pinned versions/checksums, minimal approved dependency network allowlist; use vetted synthetic fixture offline |

Use nonroot processes, read-only base, separate writable candidate, bounded temporary storage, no host mounts, no access to instance metadata, no raw Docker socket exposure, no privileged containers, explicit egress controls. Use a trusted runner management layer and verify the enforcement on the actual environment; if the platform cannot provide effective containment, do not run untrusted code. Disposable fixtures only for real-runner M1B. No automatic permission escalation or cut-and-paste secrets into prompts.

## 2. Configuration ownership and roles (M5)

| Level | Owner | Settings |
|---|---|---|
| System | Admin | approved providers/models, quotas, isolation policy, allowed network routes, audit/retention, credential management |
| Project | Lead | repository, approved base branch, allowed paths/tools, coding conventions, test commands, reviewer policy within system limits |
| User | Developer | allowed preferences/model selection, notifications, task ownership, view own/project evidence, cancel owned tasks |
| Read-only | Viewer | explicitly authorized project metadata and sanitized evidence only |

Authenticate via a trusted OIDC provider or approved identity mechanism; map identities server-side. For local development a test-only auth stub must be disabled outside dev mode. All requests enforce organization/project/role and ownership. Never trust a client-supplied user ID or webhook issue text as authorization. Use project membership to select approvers; record actor, time, revision and digests. A project lead can approve on behalf of task owner only if policy explicitly grants it.

## 3. GitHub integration

Start M4 with an explicitly authorized test repo. Prefer a GitHub App with minimal repository access and short-lived installation token; use read-only tokens for intake and checkout where possible. Publisher only receives permissions needed for branch/push and draft PR. No admin/settings, release, deployment or merge permissions beyond explicit requirements. Keep checkout credentials out of the runtime sandbox; use authorized trusted fetch and strip secrets safely. Configure protected target branch with required CI and human review where GitHub plan/settings allow. If protections cannot be verified, no automated publish/merge to main; use draft PR only after explicit owner approval.

Validate webhook signature using HMAC-SHA256 over exact raw body and constant-time comparison before parsing; authorize installation/repository/event type and triggering actor. Deduplicate delivery ID and authorized task request; handle redelivery and lost responses. Prefer explicit agent-ready label or action by an authorized actor, not every issue/comment. Treat issue content as data. Reconcile branch head and existing PR on worker restart; never force push or reuse a branch not owned by this run. Log operation IDs rather than tokens.

Official references:
- https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries
- https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/authenticating-as-a-github-app-installation
- https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches

## 4. Usage and stop policy

Begin with configurable two concurrent active runs overall, one per repository, per-user limit one, 30 minutes active execution, two repairs, three safe transport retries. These are starting defaults, not tested capacity. Budget reservations before expensive execution; ceiling must be approved and measured. For provider APIs with reliable cost report, settle actual amount (integer currency minor units), preserve estimate and unknown values separately. For subscription-backed or opaque usage, enforce runtime/call/attempt caps and report unknown money cost; do not assume ChatGPT Plus covers unattended shared-team usage. Team settings must comply with provider authorization and billing terms. No spend authorization in this specification.

On timeout, exhausted budget, repeated error, blocked permission, unclear requirements or unresolved side effect, persist stop reason, stop runtime, notify task owner (local terminal/report initially, integrations later). Include concise failed gate, exact evidence, cost if known, last candidate ID and next human decision; no blind retries. Release active reservation only when safe. Record explicit cancellation and teardown confirmation separately.

## 5. Observability

Structured logs with request_id, org_id, project_id, run_id, step_id, attempt, state, event, duration and stop reason, no authorization headers or full prompt by default. Metrics: queue depth/oldest wait, active runs, latency by stage, success rate, repair/stop reason, usage/reservation reconciliation, lease expiry, termination uncertainty, publication reconciliation. Avoid high-cardinality IDs as metric labels; use logs/traces for IDs. Add health/readiness probes for API and worker. Trace provider requests and DB operations where safe. Redact secrets before storage and expose minimal evidence to users.

Store check output and diffs privately; define project-scoped retention, max size/truncation and expiry (e.g. 30 days configurable, audit retained longer per policy). Require evidence digest and metadata retention to explain decisions even after artifact expiry. No personal/private content in public demos or PR bodies.

## 6. Deployment checklist (M6 local single-user; owner revision)

The approved priority is a local appliance: application, PostgreSQL and later
web UI in one persistent container. Retain organization/project scoping for the
same person working across accounts. Publish the UI/API on host loopback only;
DB stays private. Back up and restore the persistent data volume, coordinate
DB readiness/migrations and graceful shutdown, and recover runner journals on
restart before reusing work. Never expose the appliance's secrets, database
or Docker control socket to an execution workload. See [local-first design](local-first.md).

The cloud checklist below is deferred optional work, requiring a separately
approved environment and budget:

- Docker Compose on development workstation; private persistent PostgreSQL volume; version-pinned images, health checks and migrations.
- Choose VM capacity only after measuring CPU/memory/disk for concurrent runners. Public endpoint HTTPS only; DB and runtime control ports private. Keep runner isolated from secret-containing control plane. Use least privilege cloud identity and private secret storage.
- Back up database and required private artifacts; encrypt transport/storage; verify a restore in a test environment. Document recovery after worker loss, leased task reconciliation, server reboot and credential rotation. Never equate a snapshot with a tested restore.
- Run CI on each PR, production application deployment manually approved; document shutdown/cancellation and upgrade/migration procedure. Define alert thresholds from measured baseline. No cloud purchase or deployment until separately approved.

## Live synthetic credential/execution split (issue #31)

OpenCode is a trusted text-only credential helper with denied tools, separate from
network-disabled disposable Go execution. Candidate AST scope, frozen checks,
current-fence operation evidence and stored owner approvals are all mandatory;
unknown termination retains quarantine/quota. Native retry metadata is bounded
and cannot grant tool use or replay uncertain operations. See the
[live security and recovery boundary](opencode-live-workflow.md).
