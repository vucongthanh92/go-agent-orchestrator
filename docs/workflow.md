# Workflow, authority and verification

## 1. End-to-end state machine

A Task is a request tied to an immutable issue revision and repository base SHA. A Run is one execution of that request under an approved project-policy snapshot. A Step is a recorded attempt within a run. Only orchestrator transitions update the authoritative state; runtime completion is an input, not proof.

| State | Action | Next allowed outcome |
|---|---|---|
| QUEUED | validate project, policy and quota; claim run | PLANNING, NEEDS_HUMAN, CANCELLED |
| PLANNING | read ticket/base, propose scope, files, risks and acceptance | WAITING_PLAN_APPROVAL, NEEDS_HUMAN |
| WAITING_PLAN_APPROVAL | authorized owner approves plan digest + base | TEST_DESIGN, CANCELLED, NEEDS_HUMAN |
| TEST_DESIGN | separate test author proposes checks; executor proves regression on base where relevant | WAITING_TEST_APPROVAL, NEEDS_HUMAN |
| WAITING_TEST_APPROVAL | owner reviews and freezes acceptance bundle/check commands | IMPLEMENTING, CANCELLED, NEEDS_HUMAN |
| IMPLEMENTING | developer writes candidate in disposable scoped workspace | VERIFYING, RETRYING, NEEDS_HUMAN |
| VERIFYING | independent executor runs frozen checks + policy checks | REVIEWING, RETRYING, NEEDS_HUMAN |
| REVIEWING | read-only reviewer assesses issue, diff, scope and actual evidence | READY_FOR_PR, RETRYING, NEEDS_HUMAN |
| RETRYING | allowed retry; same approved plan/checks, bounded attempt | IMPLEMENTING or retryable prior stage, NEEDS_HUMAN |
| READY_FOR_PR | freeze verified candidate SHA; optional authorized request to publish | PUBLISHING, CANCELLED, NEEDS_HUMAN |
| PUBLISHING | reconcile/create scoped branch and draft PR | PR_CREATED, NEEDS_HUMAN |
| PR_CREATED | record URL, head SHA; CI runs independently | HUMAN_REVIEW, NEEDS_HUMAN |
| HUMAN_REVIEW | designated human reviews exact current head and CI | MERGED (observed), NEEDS_HUMAN, CANCELLED |
| MERGED | record external evidence of human merge | terminal |
| NEEDS_HUMAN | stop automation, include actionable reason/evidence | new run with explicit approval, or cancel |
| CANCELLED | operator-requested cancel with confirmed termination | terminal |
| FAILED | unrecoverable error with no possible automated continuation | terminal |

Any active execution may transition to NEEDS_HUMAN or FAILED when a non-retryable error is observed; only declare CANCELLED after required teardown is confirmed. Waiting states do no active agent work, do not hold a worker slot or runner, and have a configurable expiry. READY_FOR_PR is a valid completion of the offline demo: it does not imply a PR exists. MERGED is observed from trusted GitHub state; never automatically merge.

Persist state changes, step outcome and audit event in one transaction; use version/lease fencing. If plan, acceptance bundle, policy, approved base SHA or scope changes, invalidate dependent evidence and wait for renewed approval. If candidate changes after verification, clear verification/review authorization and re-run all gates. If target branch advances, reconcile/rebase only under a renewed approved base and reverify. No hidden rebases/pushes.

## 2. Role contract and evidence

- **Planner** (read-only base): returns structured plan: goal, out-of-scope, permitted paths, risk flags, proposed commands, criteria and questions. Owner approves.
- **Test author** (separate session): proposes immutable acceptance test files and check manifest against approved base, no production edits. Run acceptance on base for a bug and prove the failure is the intended regression, not compilation, missing dependencies or an invalid test. For net-new feature document why a failing-base check isn't meaningful or expected; owner explicitly accepts alternative evidence.
- **Developer**: receives approved plan and frozen check references; writes only allowed paths in candidate workspace. May write supplemental unit tests; cannot replace approved test bundle, policy, CI gates or verifier evidence.
- **Independent test executor**: trusted Go control logic launches explicit argv commands in sandbox, not an agent declaring success. Inject/copy read-only acceptance bundle verified by SHA-256; check digest before/after. Bind checks to base/candidate commit plus workspace manifest. Record check ID, command, exit code, time, output digest, artifact reference, and classification. Never execute arbitrary shell from issue/model response.
- **Reviewer** (separate read-only session): reads ticket revision, scope, base/candidate digests and actual validation results. Returns findings with severity/path/evidence; verdict PASS/CHANGES_REQUIRED/BLOCKED. Orchestrator policy blocks high/critical findings and requires resolving all owner-defined blocking findings. Agent confidence alone is not acceptance.
- **Publisher**: trusted orchestrator process using scoped credentials; only receives verified immutable commit. No credential exposure to worker sandboxes.
- **Task owner**: human authenticated and authorized for project. Approves both plan and acceptance checks; may cancel; explicitly permits draft publication. Final merge occurs outside the agent by authorized human under required CI/review.

Separate test and developer sessions are useful but are not an independent guarantee if they share model/provider or workspace. Independent execution, frozen checks, isolation and human approvals are the contractual safeguards.

## 3. Synthetic example: duplicate event credit (M1A)

Task: fix a fixture that credits the same synthetic event twice. The fixture contains no Courier/production data or credentials. Approved invariant: two deliveries of ID E1 with amount 100 must credit exactly 100, not 200.

1. Copy known broken base to an isolated directory; capture base tree digest (M1A) or Git SHA (later). Compile successfully and demonstrate the regression-specific failure.
2. Freeze approved acceptance bundle plus expected failing assertion. Display approval summary and digest; offline demo can use explicit recorded test-only approval (flag or interactive input), not fabricated approval for real tasks.
3. Fake runtime applies a deterministic patch only to permitted code paths in a candidate copy. Capture candidate digest and diff.
4. Independent executor runs the exact same acceptance test and normal Go checks on candidate. Check acceptance digest and paths; classify failures.
5. Read-only fake reviewer evaluates gates; display READY_FOR_PR, evidence and candidate ID. No PR or external repo writes.
6. Separate forced-timeout scenario: enforce deadline, terminate fake job and confirm no later candidate writes. Stop in NEEDS_HUMAN (reason TIMEOUT), zero repairs. State explicitly this tests orchestration, not live OpenCode termination.

## 4. Retry and cancellation

Suggested starting limits (configurable, not performance or cost claims):
- global max active runs 2, per repository 1; later per-user limits.
- active execution deadline 30 min per run; individual steps have bounded timeouts; owner wait separate.
- max 2 implementation repairs after initial attempt; max 3 transport retries after original request only when safe, with capped exponential backoff and jitter.
- optional API cost budget USD 2-5 per run, explicitly configured/authorized. Subscription usage is not equivalent to metered API costs.

| Error category | Rule |
|---|---|
| Transient read/transport error | retry only safe idempotent read, bounded with jitter |
| Tool/compile/test failure with evidence | repair only in approved path/checks, below budget, new candidate then all checks/review |
| Repeated equivalent failure | stop after duplicate fingerprint or policy cap; show exact finding |
| Invalid scope/permission, unclear requirement, missing secret | NEEDS_HUMAN; no automatic escalation |
| Budget/deadline exceeded | stop; no automatic repair; release quota only after execution reconciled |
| Runtime disconnect or ambiguous submission/publication | reconcile by persisted session/operation/branch IDs, never blindly re-submit |
| Unconfirmed termination or side effect | quarantine and NEEDS_HUMAN; do not reuse candidate or runner |

Cancellation is cooperative orchestration plus actual process/session/container teardown. Stop accepting new work for run; signal provider interrupt; stop the dedicated server/process group or sandbox; wait for confirmation; revoke temporary access; record result. HTTP context cancel alone is insufficient for shared servers. Persist a cancellation request so worker crashes cannot erase it. No publish or mutation of candidate after confirmed stop (audit records may still be written). Unconfirmed stop is unsafe even if the API reported timeout.

## 5. Verification and publication gate

Candidate can be READY_FOR_PR only if: authentic valid approvals, base + plan + scope + tests unchanged, actual required checks pass and evidence matches candidate digest, no blocking review findings, limits respected, runner no longer writing candidate, no cancellation, and final diff within allowed paths.

Publication additionally requires recorded authorization, scoped credentials, branch/head reconciliation and protected target branch. Persist unique operation key before external calls. Draft PR body includes issue link, plan summary, verified commands/results, base/candidate SHA, review findings, limitations; never paste secrets or full private logs. GitHub CI independently validates exact PR head; later PR commits invalidate prior approval. No automatic merge.

## Live synthetic profile (issue #31)

`runtime: "opencode"` opts a duplicate-credit fixture task into the explicitly
configured live worker. The existing state/owner approval protocol remains;
proposals expose actual model output, profiles and verifier image. PostgreSQL
records each role/check submission before execution and fences all completion.
See the [live workflow runbook](opencode-live-workflow.md) for limits and opt-in tests.

## Task-local agent assignments (issue #41)

Managers may assign different approved providers/models to each task's roles;
role, primary/subagent hierarchy and priority are separate concerns. The initial
configuration boundary freezes a per-task/revision assignment snapshot. Developer
uses a separate isolated-runtime kind; Test Executor remains deterministic Docker.
An optional `publication_author` (for example Codex) may draft PR text, while the
Go Publisher alone performs approved GitHub side effects. No model receives
publication authority. See [task role assignments](task-role-assignments.md) for
examples, gates and explicit implementation limits.
