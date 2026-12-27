# Local-first product direction

The owner approved this direction after PR #29. The primary user is one person
on a local machine, managing work across multiple projects and organizations.
Issue #44 clarifies the first-run owner flow: sign up/sign in → local workspace
→ organization → project → repository/source connection → imported request →
task. There is one session identity, with no member selector. Team/cloud UX is
deferred. See [onboarding and intake design](local-onboarding.md).

Existing membership/auth boundaries remain useful for scoping credentials,
repositories and approvals; remote multi-user hosting is not the initial goal.

## Deployment target (planned, not shipped by issue #30)

```text
Local browser -> 127.0.0.1:<web-port>
                     |
        Persistent application container
        - Go API / worker
        - PostgreSQL (private socket/loopback)
        - built local web UI, served by Go (later)
        - supervised startup / readiness / graceful stop
        - persistent data volume, schema agent_orchestrator
                     |
        trusted runner management boundary
                     |
        disposable per-attempt runner containers
        - isolated workspace and read-only base
        - bounded resources, explicit network policy
        - no DB, GitHub credentials or Docker socket
```

This keeps the application and database together as requested. Temporary job
containers are execution sandboxes, not separately deployed application/DB
services. The trusted manager needs Docker control access; this is powerful
host authority and must stay out of job containers. Do not use privileged
Docker-in-Docker or mount the host home directory into an agent.

The appliance needs an init/supervisor for PostgreSQL and Go processes: await
DB readiness, run `cmd/migrate`, start API/worker, stop new claims on shutdown,
confirm active runtime teardown, then stop the DB. Keep one persistent schema;
tests use auto-cleaned temporary namespaces. Bind the API to the container's
network interface for port publishing, but publish only host loopback. This
requires deployment configuration work; today's API remains a host-loopback
local process and today's Compose file starts only the development database.

Local acceptance must demonstrate the same owner identity managing projects
in two organizations without duplicate user setup or credential cross-use.
Organization/project onboarding APIs and the first-run browser flow are part
of later appliance/UI work; the current bootstrap CLI alone does not establish
that experience.

Persist PostgreSQL data, private identity/provider settings and lifecycle
journals in separate private paths within the data volume. Restart/recovery
must reconcile old runner IDs and ambiguous publication operations instead of
resubmitting jobs. Test a backup by restoring it into a separate disposable
environment. An image update is not permission to reset user data or repeat DDL.

## Implementation order

1. Issue #30: isolated RunnerManager with synthetic workload checks, complete
   stop confirmation and quarantine. No LLM calls or application packaging yet.
2. A separate issue/branch: real OpenCode workflow. Codex primary (priority 100),
   Gemini subagent (priority 50), explicit minimal supported configuration.
   Preserve owner plan/test/publish decisions, frozen checks, independent test
   execution, review and usage caps. Provider connectivity must be verified
   against the installed CLI contract; do not copy host auth/HOME or inject
   general DB/GitHub secrets into the runner to get it working.
3. M6 local appliance packaging and operational acceptance.
4. Local web UI: the owner supplied Warm Editorial references and approved the
   React foundation in issue #34. See [web scope](web/foundation.md). The current
   preview is read-only; full API UI and appliance work are separate slices.
   Orca remains a reference, not a specification or authorization to copy code.

## Orca research for the later UI

Reference: [stablyai/orca](https://github.com/stablyai/orca), inspected at
commit `ce5d7aa49f1e0b82dacd00f6cf81f55b3a22c0ed`. The repository reports MIT
licensing. No source code or UI assets are copied in this change. Check file
licenses and attribution before any later reuse.

The repository has a React-based renderer, Electron integration and a separate
[web entry](https://github.com/stablyai/orca/blob/ce5d7aa49f1e0b82dacd00f6cf81f55b3a22c0ed/src/renderer/web-index.html).
Its [component organization](https://github.com/stablyai/orca/tree/ce5d7aa49f1e0b82dacd00f6cf81f55b3a22c0ed/src/renderer/src/components)
separates sidebar/workspaces, task pages, terminals, diffs, artifacts and
orchestration. This is a source-level study, not a visual/runtime evaluation
of a locally installed Orca build.

Candidate patterns for our smaller local web app:

| Area | Adaptation |
|---|---|
| Sidebar | organization -> project -> task/run, with clear active scope |
| Work list | queued, running, waiting for owner, stopped/quarantined, PR ready |
| Run workspace | stage timeline, agent/profile, limits/usage and stop reason |
| Review panel | approved plan/tests, immutable digests, diff and real check evidence |
| Owner inbox | explicit plan/test/publish decisions; no model-supplied approval |
| Settings | per-org credentials and per-project configuration; secrets never echoed |

Use our Go HTTP API as the authority, with scoped queries and safe event
streaming; do not transplant Electron IPC/preload privileges into the browser.
Prefer a small web client and static build assets served by Go over requiring
a desktop runtime or another always-on frontend service. Retain local auth,
origin/CSRF protections and explicit approvals even on a single-user machine.
