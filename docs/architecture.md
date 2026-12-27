# Architecture and scope

The current local team acceptance flow is documented in
[full-flow.md](full-flow.md), with [verified scope and limits](progress-through-m5.md).
The general runtime and deployment topology below remain the design target;
the runnable default executes only the built-in synthetic fixture.

## 1. System boundary

The platform is a control plane for development tasks, not an editor. It accepts a ticket, governs work by role, maintains durable evidence, and publishes an authorized change. Issue text, model responses, code, tests and tool outputs are untrusted inputs. The project owner sets scope and limits.

### In scope

- Ingest GitHub Issues first; manual CLI in M1, webhook/API in M4.
- Plan, design acceptance checks, implement code, independently verify, and review.
- Govern concurrency, usage, cancellation, retries and audit.
- Create a draft PR using a separate publisher after verification and explicit authorization.
- Support multiple users and projects in a centrally managed deployment (M5+).

### Out of scope for MVP

Jira/Slack integrations, advanced metrics dashboards, arbitrary distributed agent mesh, custom model training, automated merge, cloud production deployments, microservices split, Kafka, Redis and Kubernetes. The local management web UI is planned in the revised M6. Jira is a later intake adapter; don't bind domain entities to GitHub.

## 2. Logical flow

```mermaid
flowchart TD
    I[Issue / manual task] --> API[Orchestrator API]
    O[Task owner] -->|Approve plan and acceptance checks| API
    API --> DB[(PostgreSQL: tasks, runs, approvals, evidence)]
    DB --> W[Scheduler / worker pool]
    W --> R[Isolated runner per attempt]
    R --> P[Planner: read only]
    P --> T[Test author: creates checks]
    T --> D[Developer: scoped changes]
    D --> V[Independent test executor: frozen checks]
    V --> Rev[Reviewer: read only]
    Rev --> W
    W -->|Verified, authorized| PUB[Scoped GitHub publisher]
    PUB --> PR[Draft pull request]
    PR --> CI[Required CI + human review]
    CI --> H[Human merge]
```

The approval and state gates in workflow.md, not this diagram, define the exact sequence. Agent roles are logical permissions and instructions, not necessarily separate servers, providers or simultaneous processes. Use separate sessions and immutable evidence; independent reviewer model/provider is optional but independent authorization and test execution are mandatory.

### Agent profiles and scheduling priority

The initial OpenCode setup has two named profiles. An agent's ID is stable
across model changes, and its display name is used in reports.

| Profile ID | Display name | Mode | Default priority |
| --- | --- | --- | ---: |
| `codex-primary` | Codex Primary | `primary` | 100 |
| `gemini-assistant` | Gemini Assistant | `subagent` | 50 |

Codex Primary is the default entry point for agent work. Gemini Assistant
handles explicitly delegated, bounded work and returns its result to the parent
session. The workflow assigns roles such as planner, developer, and reviewer
separately from these profiles. Delegation must respect the assigned role,
workspace scope, and budget. The orchestrator still owns all workflow
transitions, approval gates, and verification decisions.

When an agent-job queue is introduced, pick the highest numerical priority
among eligible jobs and use FIFO for ties. A delegated job required by a
waiting parent inherits the parent's effective priority until it returns,
while existing concurrency and quota limits still apply. Priority applies
at dispatch and does not preempt work already running. Profile mode and
priority do not grant tool, approval, or publication permissions.

## 3. Component contracts

| Component | Owns | Does not own |
|---|---|---|
| API / intake | authentication, input validation, task creation, approvals, query/cancel endpoints | executing arbitrary code or granting model access |
| Workflow | state transition rules, immutable approval reference, gate decisions | interpreting unverified model claims as test evidence |
| Scheduler / worker | queue claim, heartbeat, retries, deadline, resume/reconcile | inventing authority, doing blind external retries |
| Quota manager | reservations, budget enforcement, usage ledger, concurrency | assuming reported costs are exact |
| Runner | immutable base, disposable workspace, resource limits, process/session teardown | repo write tokens, approval, publication |
| Runtime adapter | submit/poll/stream/interrupt and normalize runtime results | final task status or merge rights |
| Test executor | independent actual command execution; capture exit, digest, duration | editable acceptance snapshot or model-declared PASS |
| Reviewer | code/scope risk assessment using actual diff/evidence | edits or weakening checks |
| Publisher | branch, commit and draft PR creation, reconciliation | model-driven merges, deployment or credentials export |
| Persistence | durable state, leases, artifacts, audit | long transactions across external calls |

## 4. Repository and dependency layout

Target layout (introduce incrementally; M1A only needs demo command, workflow, runner/fake and fixtures):

```text
go-agent-orchestrator/
  AGENTS.md
  README.md
  go.mod
  cmd/
    demo/
    api/
    worker/
  internal/
    task/              domain entities, IDs, validation
    workflow/          transitions, gates, role contracts
    scheduler/         lease/worker pool, retries
    quota/             reservations and ledgers
    agent/             consumer-owned runtime interfaces
    runner/            workspace, limits, independent verifier
    provider/opencode/ adapter (M1B+)
    provider/fake/     deterministic fixture
    integration/github/
    auth/
    store/postgres/
    observability/
  testdata/            synthetic repository fixtures only
  migrations/
  configs/             examples, no secrets
  deployments/
  docs/
```

Keep domain packages free of SQL/HTTP/provider imports. Implement consumer-owned interfaces in adapters. API and worker compose dependencies in cmd; store and provider are outward adapters. Reuse one go.mod; separate packages, not artificial service boundaries. Compose deploys API and worker independently from the same codebase; run a host-controlled or otherwise isolated runner service as needed without mounting a powerful container socket into an untrusted process.

## 5. Deployment topology

**M1A local:** one command on Mac/Linux; temporary copies of a synthetic fixture; offline fake; no DB or Docker required.

**M1B local opt-in:** isolated disposable runner with pinned OpenCode; verify actual termination and process/session ownership; no GitHub publishing. Requires approved provider access and a small budget; use fixtures only.

**M2-M5 local:** Docker Compose for API, worker, PostgreSQL. Runner lifecycle is controlled by trusted host/runner manager. Do not expose raw Docker sockets or elevated capabilities to code being executed. PostgreSQL volume persists tasks; store private evidence with explicit retention.

**M6 local single-user (owner revision):** one persistent Docker container
bundles API/worker, PostgreSQL and the later web UI for one local user, multiple
organizations and projects. Only the web/API port is published on host loopback;
DB/runtime control endpoints remain private. Store data in persistent volumes,
supervise service readiness/shutdown and use tracked migrations. Disposable
runner containers remain separate execution boundaries and receive neither
the appliance's DB/credential volume nor its Docker control socket. Cloud,
remote multi-user operation and managed services are optional future work.
See [local-first design](local-first.md).

## 6. Decision records

| Decision | Reason | Revisit when |
|---|---|---|
| Modular monolith, multiple binaries | Shared code and simple iteration; separate scaling without distributed transaction overhead | Independent ownership/SLAs or isolation require extraction |
| PostgreSQL-backed queue | Durable tasks plus atomic transitions; one infrastructure dependency | Measured contention, event fan-out, backlog or independent consumers require broker |
| Local-first synthetic demo | Fast, cheap, reproducible and safe | Policy is proven; owner approves actual runtime |
| Provider adapter | Runtime API changes independent of business policy | Need another provider or portability |
| Human-owned frozen checks and manual merge | Prevent self-grading and unauthorized publication | Never remove invariant merely for speed |
| Centralized config for team | Admin controls system, TL controls project, member controls allowed preferences | Multi-tenant deployment requires stronger tenant boundaries |

## 7. Success metrics

Measure task duration, queue wait, stage durations, actual verified pass rate, repair attempts, termination uncertainty, human interventions, reviewer findings and cost (or unknown cost). Do not invent SLA or cost savings prior to measurement. Demo success is reproducibility and trustworthy evidence, not benchmark performance.

## Additional native CLI protocol adapters (issue #41)

Claude Code, Codex CLI and Gemini CLI now have separate provider packages beside
OpenCode, plus immutable agent role/delegation routing and pre-submission-only
fallback. This is an offline protocol/policy slice, not live worker activation.
A verified text-only executor and persisted selection/approval integration are
required before native calls. See [CLI providers](cli-providers.md).

The issue #41 follow-up now includes an assigned task worker and native text-only
executor; see [current assigned worker scope](assigned-worker.md). Native Codex
text-only remains blocked and online Developer credential proxy work is separate.
