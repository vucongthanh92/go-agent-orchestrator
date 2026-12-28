# Phased implementation plan

**Method:** a series of small reviewable branches/PRs. Do not implement all milestones in a single Codex task. No later milestone without owner's explicit approval. Acceptance gates below are measurable, not estimates of completion. Four weeks part-time for M1-M4 is a planning hypothesis, not a delivery commitment; M5-M6 are separate.

## M1A: Offline minimal policy demo (first PR)

Goal: prove orchestration and acceptance evidence without provider credentials, external services or GitHub writes.

| Task | Expected output |
|---|---|
| M1A-01 | initialize one Go module, preserve README, create minimal packages/demo entry point |
| M1A-02 | synthetic broken base + controlled fake patch; deterministic fixture approval and canonical digest |
| M1A-03 | minimal state machine and policy gates, role outputs through consumer interfaces, isolated temporary workspace |
| M1A-04 | trusted test executor with independent real Go checks, check classification and evidence |
| M1A-05 | fake runner timeout/cancel with confirmed termination, no post-stop candidate writes, decision report |
| M1A-06 | table-driven tests and documented 90-second demo commands, clear known limitations |

**Acceptance**
- Build/run on local Go without internet dependency, credentials, Docker or DB. Chosen Go version documented and compatible with CI/toolchain.
- Proposed interface: `go run ./cmd/demo --scenario success` prompts for mock plan and test approval or uses an explicitly documented fixture-only opt-in approval flag; no silent approval for real work. Prints structured summary with state, base/candidate IDs, check IDs/outcomes/digests, duration and stop reason.
- Base check fails for the actual duplicate-credit invariant, not compilation/infrastructure; same frozen test digest passes on candidate. Confirm allowed diff and independent review. Report READY_FOR_PR; do not create GitHub PR.
- `go run ./cmd/demo --scenario timeout` produces NEEDS_HUMAN with timeout reason, zero repairs, no candidate edits after confirmed stop. Demo success refers to expected stop, not successful implementation. Document exit-code semantics.
- Tampered acceptance bundle, out-of-scope path (including escape/symlink), invalid transition, missing/changed approvals and simulated reviewer block all prevent READY_FOR_PR. Tests validate policy even when fake runtime reports success.
- Verify `go test ./... -count=1`, `go test -race ./... -count=1`, `go vet ./...`; show results and explain any missing checks. Use deterministic clocks/fixtures instead of flaky sleep-dependent tests if possible.
- A fake runner proves orchestration policy, not real model quality, real runtime isolation or live cancellation.

## M1B: Real OpenCode adapter (separate opt-in)

Dependencies: M1A accepted; owner approves isolated fixture runner, pinned version/model and usage cost before any live call.

- Discover installed/current release and official contract; write version-specific transport adapter with normalized errors. Mock contract tests first; decide supported CLI or HTTP API. Document command/path schema and versions; no undocumented endpoints.
- Start session, submit prompt, collect structured output and tool evidence, status and provider usage where available; idempotency/reconciliation where supported.
- Dedicated runner lifecycle, resource/network restrictions, interruption and real process/server teardown. Use only synthetic fixture; no production or GitHub write credential. If interrupt fails/unknown, quarantine.
- Demonstrate a live run only with approved provider access. Assert actual runtime stops (including descendants/shared server concerns), no post-stop writes; otherwise block milestone and explicitly report uncertainty. Fake tests remain default; real integration tests opt-in. Do not confuse idle status or client termination with job success.

## M2: Durable orchestration and API

Dependencies: approved M1A; M1B may be delayed because fake default enables safe integration. No real-provider production rollout without M1B.

- Introduce migration-based PostgreSQL schema, task/step/approval/evidence repository, API and worker commands. Docker Compose local dependencies, volume and health checks.
- Implement transactional queue claim, lease/heartbeat/fencing, per-repo lock/reservation, idempotent intake and recovery. Move in-memory states to persistence; keep domain independent.
- Implement plan/test/publish approval records (publish action later), cancel intent, bounded retries, quota reservations (fake usage initially), metrics/logs.
- Acceptance: duplicate concurrent claims or identical intake keys produce one active run. Kill worker midstep, restart and reconcile without duplicate work; stale worker cannot advance state. Cancellation persists across restart; expired lease does not imply safe teardown. State and audit atomic. Test with real PostgreSQL integration (opt-in) and unit fixtures. Re-run full M1A acceptance.

## M3: Multi-role workflow and isolated verification

Dependencies: M2 accepted; real-provider runs require M1B acceptance.

- Define typed planner/test author/developer/reviewer output schemas, role-specific policies and independent sessions; approved plan + acceptance freeze and digest binding.
- Separate test execution from model; capture real commands and artifacts, verify scope and candidate digest before/after. Implement failure classification, limited repairs and review findings policy.
- Integrate trusted runner manager and opt-in real adapter; default fake. Enforce isolation and stop behavior with fixtures.
- Acceptance: false model success cannot pass failed tests; test edits outside approved boundary blocked; review CHANGES_REQUIRED triggers bounded repair then reverify; repeated equivalent error, unknown termination or budget exhaustion stops and notifies owner. Changed candidate invalidates evidence. Owner approval is not supplied by model.

## M4: GitHub Issues and authorized draft PR

Dependencies: M3 accepted, owner explicitly authorizes a test repository and GitHub credentials.

- Intake authorized GitHub Issue event with HMAC, actor allowlist and dedup. Keep manual task API. Use trusted checkout to immutable base.
- Separate scoped publisher: branch naming using task/run ID; verified candidate commit only; draft PR with issue link and evidence. Record operation before network request; reconcile missing response.
- Human reviews and merges outside agent under required CI checks. Listen for authorized PR changes, invalidate stale candidate verification, record merge/close from trusted source. Never merge automatically.
- Acceptance: invalid signature/unauthorized actor rejected; duplicate webhook creates only one task; stale candidate rejected; ambiguous publication results in at most one intended PR (reconcile before retry); no publish without stored authorization; no secret leakage in diff/PR/logs. Branch permissions and actual CI behavior verified for target repo. If no credentials, finish mocked tests and state missing live verification.

## M5: Team readiness

- Auth/RBAC and project membership, versioned system/project settings, per-user quota/usage ledger and notification preferences; owner approves durable checks.
- Centralized administration, not per-member OpenCode setup. CLI/API first; optional simple UI later only if it serves the demo.
- Acceptance: unauthorized users cannot access other project state/artifacts, spoof owner approval or bypass quota; concurrency and budget race tested; config revision invalidates downstream approval; settlement/restart is idempotent. Demonstrate two distinct test users/projects with synthetic data.

## M6: Single-user local appliance and operating procedures

Owner revised this milestone after PR #29: prioritize one person on one local
machine, managing multiple projects and organizations. See [local-first design](local-first.md).

- One persistent Docker container bundles the Go application (API/worker),
  PostgreSQL and, later, the local web UI. Serve built UI assets from the Go
  application; do not require Electron. Keep one `agent_orchestrator` schema.
- Persistent volumes retain database, private settings and runner journals.
  Supervise child services, wait for DB readiness, apply pending tracked
  migrations once, then start API/worker; coordinate graceful shutdown.
- Publish only the web/API port on host loopback. Keep database and runtime
  control ports private. Retain scoped auth, project/org boundaries and explicit
  owner approvals even with one human user.
- Untrusted execution uses disposable isolated runner containers managed by
  the trusted control plane, with no database/credential/socket mounts. The
  application/DB sharing a container does not grant them to coding workloads.
- Acceptance: smoke through the actual local entry point; persistence after
  restart, tested backup/restore, migration replay, worker/runner reconciliation,
  resource/timeout controls, health and clear local failure reports. No runaway
  schema creation or automatic merge.
- The owner supplied Warm Editorial UI documents and approved a React web
  foundation in issue #34. See [web foundation](web/foundation.md). Authenticated
  screens and appliance acceptance remain separate work. Orca is a reference;
  do not copy its Electron integration or treat it as the complete UI contract.
- Cloud hosting, managed DB, remote multi-user operation, Jira/Slack and larger
  infrastructure become optional later work with separate owner approval.

### Approved prerequisite before the local appliance

1. RunnerManager: bounded filesystem/network/CPU/memory/process/time, durable
   lifecycle and verified complete teardown; quarantine plus NEEDS_HUMAN when
   stop cannot be confirmed. Default checks use synthetic workloads.
2. Real OpenCode workflow: Codex primary, Gemini subagent at the lightest
   explicitly verified configuration, separate role sessions, approvals and
   frozen independent checks. Verify installed runtime capabilities and a safe
   provider-connectivity/credential boundary before a live coding run. The
   current offline runner has network disabled and no provider credentials.

## Cross-milestone test matrix

| Scenario | Required evidence |
|---|---|
| Base regression; unchanged acceptance candidate pass | exact manifest digest, check exit and expected assertion on base; candidate passes |
| Tampered checks or changed candidate | gate invalidation; no READY_FOR_PR |
| Scope escape/symlink | rejected before publication |
| Model claims success with failed command | real executor result wins |
| Timeout or ambiguous interrupt | teardown verified or quarantine; no next writes/publish |
| Retry duplicates same failure | stop with classified reason |
| Concurrent queue claim / lost worker | one valid lease, fenced stale transitions, actual run reconciled |
| Duplicate webhook / lost PR response | dedup and reconciliation; one logical operation |
| Quota exhausted or unknown usage | bounded calls/time; reservation/settlement evidence |
| Unauthorized actor or cross-project query | denied, audited without data leak |

## M1A kickoff prompt for Codex

Copy this prompt into a coding task with the repository selected and the specification reviewed:

```text
Implement ONLY milestone M1A from docs/implementation-plan.md for
go-agent-orchestrator. Read AGENTS.md and all linked specifications first.
Preserve the existing README; add a concise demo section documenting the
offline success and timeout scenarios.

Use one Go module, a synthetic fixture, deterministic fake runtime, approved
frozen acceptance test and independent real Go test execution. Demonstrate
that the regression fails on base for the intended reason and passes on
candidate with identical acceptance digest. Enforce state/gate rules, scope
checks and explicit demo-only approval. Timeout must stop and return
NEEDS_HUMAN without blind retry or later candidate writes.

Keep the first change small and testable. Do not add PostgreSQL, web servers,
real OpenCode, external model requests, GitHub API/PR integration, Docker,
cloud deployment or any paid service in this task. Do not fetch private
repositories, use real credentials, publish or push. Report blockers rather
than weakening accepted checks. Work on a local reviewable branch/worktree
if authorized; do not overwrite unrelated work.

Run the documented demo entry points and required Go unit/race/vet checks.
Report the files changed, commands and observed results, limitations and
what needs review. Stop at M1A; wait for owner review before M1B.
```

### Issue #31 implementation progress

The live synthetic profile now integrates typed independent Codex/Gemini sessions
with PostgreSQL/API approvals, fenced operation/usage records and isolated Go
verification. The owner-approved Flash-Lite test configuration completed native
role flow and API cancellation. Publication remains a separate owner-authorized
operation; full-flow integration mocks GitHub and does not claim an external PR.
See [execution, checks and scope](opencode-live-workflow.md). General repository
coding and the M6 appliance are later work. The React foundation is now separately authorized in issue #34; see [web scope](web/foundation.md).


### Issue #34: React web foundation and learning

The approved initial slice adds a read-only Warm Editorial preview, exact frontend
stack/lockfile, local fonts, responsive routes/components, unit/browser checks and
an optional Go static-assets bridge. The owner is learning React; maintain the
[Vietnamese learning guide](web/react-learning.vi.md) tied to actual components.
No real approvals, token storage, model calls, DB migration or M6 deployment are
part of this slice. Continue with authenticated reads only under a new scoped task.

### Issue #41: assigned local CLI execution

The owner selected local Claude Code, Codex CLI and Gemini CLI alongside
OpenCode, then authorized process executors, per-task worker dispatch and offline
full-flow integration. Task intake now persists exact role assignments; worker
selection/approval evidence binds profiles, parent scope, runtime versions and
Developer configuration. Text helpers and isolated Docker Developer execution
remain separate; Docker verifies frozen tests and Go publishes after approval.

Three assigned-role full-flow scenarios passed locally on PostgreSQL 16 and 19
with real Docker verification and mock GitHub. One explicitly authorized native
Claude Haiku probe passed with confirmed process termination. Native Codex
text-only launch remains blocked pending an enforceable no-tools contract;
Gemini native execution and a real online Developer proxy/image remain pending.
The complete Go suites still encounter #35; a quota-tail observation is tracked
separately in #42. See [execution, evidence and limits](assigned-worker.md).

### Issue #44: local owner onboarding and request Inbox

Prioritize a stable single-user local session and resumable organization/project/
repository setup. Remove Demo member switching from the synthetic UI. Desired
login methods are email, GitHub, GitLab and Google (including Gmail accounts).
Study Courier identity/SSO patterns, keeping this project a modular monolith.
Public signed webhook intake and explicit task creation are now prioritized;
pull import is later reconciliation. GitHub and Jira Cloud admin/shared-secret
webhook adapters have separate contracts; team/cloud UX is later work. Real authentication/connectors are subsequent slices, not implied
by the preview change. See [contracts and acceptance](local-onboarding.md).

The #44 Web Inbox now has an explicitly approved local pairing/session bridge,
source receipt metadata and confirmed task intake. Other screens/social login
remain pending. Migration 14 is tracked; see [browser setup](web/inbox.md).

### Issue #48: local GitHub owner and onboarding

Separate OAuth App, `read:user` only, public repositories only. Local owner
claim is authorized by trusted CLI; browser sessions, resumable organization/
project setup and immutable repo bindings stay separate from source registration,
model dispatch, approval and publication. See [setup, contracts and offline
acceptance](github-login.md). Real provider consent requires owner configuration.

### Issue #52 phase A: workspace display-name editing

Owner approved organization/project name editing after PR #51. Scope is GORM
metadata mutations with current authorization, expected name versions, atomic
audit/idempotency and Web Save/Cancel/conflict/retry behavior. Archive/restore
remains deferred. See [API, migration and acceptance](workspace-name-editing.md).

### Issue #52 phase B: reversible archive/restore

Owner approved this slice after PR #53. Implement versioned organization/project
Archive/Restore, conservative run/stop/publication/quota blockers, retained history,
atomic audit and server-side race guards. No hard deletion, implicit cancellation,
source reactivation or provider call. See [operation and acceptance](workspace-archive-restore.md).
