# Per-task role assignments — owner clarification, issue #41

## Agreed responsibilities

A role identifies a workflow stage. Runtime/provider/model identifies who supplies
that stage's output. Primary/subagent and priority describe hierarchy/dispatch,
not the role itself. A manager may assign different approved providers for each
task, subject to project policy; there is no permanent Claude=Planner mapping.

| Role | Execution kind | Responsibility |
|---|---|---|
| Planner | `model_text` | API model or a verified text-only runtime proposes scope/plan; owner approves |
| Test Author | `model_text` | Propose acceptance checks; trusted executor proves the base regression and owner freezes checks |
| Developer | `isolated_runtime` | Approved OpenCode/Codex/Claude runtime changes only the candidate in a bounded sandbox |
| Test Executor | `docker_tests` | Trusted Go control launches Docker tests against frozen checks; exit/evidence decide PASS |
| Reviewer | `model_text` | API model or verified read-only agent assesses exact candidate/evidence; cannot edit |
| Publication Author (optional) | `model_text` | For example Codex prepares PR title/body using already verified evidence |
| Publisher | `go_github` | Go validates approval/current head and calls GitHub with isolated credentials |

The owner explicitly confirmed that “Publisher is Codex” means **Codex drafts PR
content; Go performs publication after approval**. No model receives push/PR
credentials or merge authority. Generated PR text is untrusted content, not a
source of repository, branch, head SHA, commands or publication authorization.

## Example task-specific assignments

| Stage | Task A | Task B (illustrative alternative) |
|---|---|---|
| Planner | Claude text-only | Codex text-only |
| Test Author | Gemini text-only | Gemini text-only |
| Developer | Codex isolated runtime | Claude isolated runtime |
| Test Executor | Docker | Docker |
| Reviewer | Claude read-only | Codex read-only |
| Publication Author | Codex text-only | Claude text-only |
| Publisher | Go GitHub publisher | Go GitHub publisher |

Every alternative still needs the corresponding profile role/model/runtime in the
administrator policy and a verified executor. It cannot be selected solely
because a user/model writes its name. A parent for a subagent must be a permitted
primary with delegation rights for that role; task-local responsibility never
widens profile capabilities. Priority inheritance does not transfer permissions.

## Fixed workflow order and gates

```text
Planner → owner plan approval
  → Test Author → base regression proof → owner freezes acceptance
  → Developer → Docker Test Executor → read-only Reviewer
  → optional Publication Author → owner publish authorization
  → Go Publisher → draft PR → CI + human review → human merge
```

A task chooses agents for stages; it does not reorder away the frozen-test,
verification or approval requirements. Each role gets an independent bounded
session/workspace as appropriate, even if the same provider fills several roles.
A repeated test/developer provider does not replace independent actual execution.
Task B has its own snapshot; changing Task B cannot mutate Task A's assignments.

## Implemented configuration boundary

`internal/agent/assignment.go` defines six mandatory roles plus an optional
`publication_author`. `FreezeTaskPlan` validates the stage kinds/order and takes
an owned copy bound to task ID, project ID and revision. Its SHA-256 digest changes
with task/assignment changes; returned copies cannot mutate the stored snapshot.

`configs/task-roles.example.json` is a synthetic example for Task A. Its model IDs
are placeholders. `configs/agent-providers.example.json` illustrates allowed
profiles, including `publication_author`; neither file is loaded by the worker.

```sh
go run ./cmd/provider-demo -task-plan configs/task-roles.example.json
```

This validates structure and emits `offline:true` with an assignment digest. It
**does not** validate credentials, project membership, runtime readiness, profile
policy or approvals, and never executes a role. Those are separate gates.

`routing.ResolveTextAssignment` resolves an exact text-role runtime/model binding
only if the profile policy permits it. It refuses Developer runtime, Test Executor
and Publisher kinds instead of treating them as text generation. `SelectBinding`
never silently substitutes another model/runtime for an explicitly assigned role.
The pre-submission automatic selection path remains available separately; if it
selects a different provider, freeze/reapprove the resulting assignment first.

The task assignment digest complements (does not replace) the policy/selected
runtime-version digests, approved scope, base/candidate and frozen-test references.
A future durable revision update must invalidate downstream approvals and reject
stale state versions. This pure configuration layer cannot itself enforce a
monotonic revision, access control, persistence or actual stage execution.

## Current limits and remaining work

Role snapshots are now carried through the task intake payload and bound by the
assigned worker to real task/project IDs. Project leads may assign profiles at
intake; runtime bindings appear in approval proposals and operation evidence.
Developer runs separately in Docker; Go Publisher consumes optional PR text only
after normal approval. Offline full flow is implemented and tested. Manager UI,
mid-run assignment editing, Model API adapters and full live native-runtime
acceptance remain out of scope. See [assigned worker](assigned-worker.md).

The CLI generator contract stays text-only. It must not be reused as a Developer
runtime that executes tools. The latter requires a separate sandboxed runtime
contract with scoped filesystem rights, resource/network limits and confirmed
termination. See [CLI adapter gates](cli-providers.md) and the existing
[workflow authority](workflow.md).

## Historical checks after the initial role clarification

- Focused `go test -race ./internal/agent ./internal/provider/routing -count=1`:
  passed, including immutable snapshots and exact task bindings.
- `go run ./cmd/provider-demo -task-plan configs/task-roles.example.json`: passed;
  emitted offline structural validation and an assignment digest, not execution.
- `go vet ./...` and `git diff --check`: passed.
- `go test ./... -count=1`: failed in the existing OpenCode observer stop-proof
  test tracked in #35; new agent/routing tests passed.
- `go test -race ./... -count=1`: passed in the subsequent full race run. This
  does not resolve the intermittent #35 failure. No runtime/test assertion fix
  or skipped check is claimed, and the repository is not declared fully green.

No native model, Docker workload, database migration, GitHub publication, push or
PR was triggered by these checks. These historical results predate the worker integration and native probe.
See [the current validation record](assigned-worker.md#validation-record) for the
subsequent Docker/PostgreSQL and real Claude checks.
