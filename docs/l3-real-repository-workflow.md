# L3 real repository workflow

**Status:** in progress. The owner approved starting this plan on 2026-12-30.
Slices 1 (#94) and 2 (#96) are implemented and described below. Later slices
are not implemented unless they are listed under the baseline.
Progress is tracked in the
[L3 Wiki plan](https://github.com/vucongthanh92/go-agent-orchestrator/wiki/L3-Real-Repository-Workflow).
Release scope and phase gates come from the
[Local Single-User v1 plan](local-single-user-v1-plan.md).

## Goal

An owner accepts an issue from a linked Go repository. The orchestrator plans
the change, freezes acceptance checks, produces a candidate in a sandbox,
verifies it independently and, after a separate owner approval, opens exactly
one draft pull request. A person merges it.

L3 is done when this works on a disposable real repository with at least one
natively verified provider, and every other provider is either verified or shown
as unavailable with a reason. The v1 release needs an owner decision if any of
the four providers stays unavailable.

## Baseline on main `968f90d`

The state machine, approvals, leases, quota, quarantine and evidence records
already exist and are reused. The parts below are still tied to the synthetic
`duplicate-credit-v1` fixture.

| Area | Today | Needed for L3 |
| --- | --- | --- |
| Intake | `task.Intake.ValidRuntime` requires the fixture ID for every executable runtime | Accept a linked project with a verified execution profile |
| Checkout | Commits are checked for reachability only; no source is fetched | Trusted fetch of the pinned SHA into a bounded workspace |
| Plan and tests | `workflow.LiveFixture` hard-codes the task, `credit.go` and two assertions | Repository-specific plan, scope and executable acceptance files |
| Developer | `runner.AssignedDeveloper` path permits changes to `credit.go` only, without network | Several files inside the approved scope and a restricted model channel |
| Verifier | Image cache and base-failure check match one fixture | Approved commands, prepared modules and a general regression result |
| Sandbox | At most 256 MiB workspace, 2 GiB memory, 10 minutes, 16 MiB archive | Measured limits for real Go repositories, still finite |
| Publisher | Writes under `testdata/published/`, uses fixture branch names and issue numbers, and calls GitHub through a `gh` login | Real paths, source issue link and the project's publish grant |
| Appliance | Worker runs `--handoff-only`; Compose gives it no Docker access | A trusted RunnerManager connection for the worker alone |
| Dispatch budget | Onboarding creates a zero budget | An explicit owner action that sets a project limit |
| Codex | Native text launch is blocked because tool denial is unproven | A verified text contract and a separate Developer contract |
| Claude | One small native probe on macOS | Linux container authentication, cancellation and restart evidence |
| Antigravity | No adapter; the Gemini CLI adapter is separate | New adapter based on the current official CLI contract |
| OpenCode | Pinned and exercised with the synthetic fixture | Revalidation in the release image |

## Flow

```mermaid
flowchart TD
    A["Accepted task: pinned base SHA and source revision"] --> B["Trusted checkout and bounded export"]
    B --> C["Planner proposes scope, files and commands"]
    C --> D{"Owner approves plan"}
    D --> E["Test Author writes acceptance files"]
    E --> F["Verifier proves the regression on base"]
    F --> G{"Owner freezes acceptance bundle"}
    G --> H["Developer edits approved paths in a sandbox"]
    H --> I["Independent verifier runs frozen checks"]
    I --> J["Read-only reviewer"]
    J -->|"bounded repair"| H
    J --> K{"Owner approves exact candidate"}
    K --> L["Go Publisher opens one draft PR"]
```

A rejected gate, provider error, exhausted limit or unknown stop ends in
`NEEDS_HUMAN`. It never continues with another provider.

## Contracts

### Execution profile

Each project gets a versioned profile that the owner approves. Its digest is
part of the plan approval, so a change invalidates later approvals.

- Repository ID and target branch come from the existing L2 binding.
- Go version and module directory. Slice 3 adds the digest-pinned verifier image.
- Named check commands stored as argument lists. The default set is
  `go test ./...`, `go test -race ./...` and `go vet ./...`. Text from an issue
  or model never becomes a command.
- Allowed and denied paths. CI configuration, Git metadata, credentials and the
  frozen acceptance files are always denied to the Developer.
- Limits for files, bytes, time, memory, processes and repairs.

The first version supports one Go module per project, public module dependencies
and Linux checks. It rejects submodules, Git LFS, symlinks that leave the
workspace, private modules and tests that need external services. The rejection
must name the reason.

### Checkout and dependencies

- The trusted control plane fetches the pinned commit with the project's read
  access, confirms the commit ID and exports regular files only.
- The token stays in the control plane. The export contains no `.git` directory
  or credential.
- Module download is a separate trusted step that checks `go.sum` and records a
  digest. It must not run repository code. Verification then runs with no network.

### Acceptance bundle

- The Test Author returns test files for paths the plan names. The owner sees
  their full content before freezing them.
- For a bug, the new check must fail on base for the intended reason, and the
  existing checks must give a recorded baseline. Compile errors, missing modules
  and timeouts are not a regression proof.
- For new behavior, the owner explicitly accepts other evidence.
- The same bundle digest runs on base and candidate.

### Developer sandbox

- Input is the exported base, approved plan and read-only acceptance files.
  Output is a file set that trusted code compares with base.
- The workload holds no GitHub, database or Docker access.
- The model credential stays outside the sandbox. A narrow proxy adds it,
  permits only the selected provider endpoint, binds use to one run and enforces
  time and request limits. The sandbox has no other route.

### Provider failure and reassignment

- An error, quota limit or deadline records known usage and stop status, then
  pauses the run.
- The owner chooses retry, reassignment or cancel. All three require a confirmed
  stop. An unknown stop keeps the quarantine, lease and reservation.
- Reassignment creates a new assignment snapshot and requires fresh approval.
  History and settled usage remain.

### Publication

- The Publisher mints a short-lived token from the project's saved publish
  grant and checks repository ID and permissions again.
- It compares base, candidate, plan, tests and approval digests before any write.
- A moved target branch needs a new base, verification and approval.
- Branch and draft PR creation keep the existing operation record, so a lost
  response is reconciled instead of repeated.
- The PR body lists the source issue, checks, base and candidate IDs and limits.

## Slices

Each slice is one issue and one PR. Offline slices come first; a native call
waits for its own approval.

| # | Slice | Depends on | Acceptance |
| --- | --- | --- | --- |
| 1 | Execution profile and real-task intake | L2 | A profile is versioned and project-scoped. A project without one stays handoff-only. Fixture tasks still work. |
| 2 | Trusted checkout | 1 | Pinned SHA is exported within limits. Wrong commit, escaping link, oversized tree and revoked access fail closed. No token reaches the export. |
| 3 | Dependency preparation and general verifier | 2 | Checks run offline on two small Go modules with different layouts. Test failure, build failure, timeout and missing module are reported separately. |
| 4 | Plan and acceptance bundle | 3 | A regression fails on base for the intended reason. A changed plan, file or profile invalidates approval. |
| 5 | Developer candidate, review and repair | 4 | A controlled emulator changes several files. Out-of-scope edits and changed tests are rejected. Repairs stop at the limit. |
| 6 | Publisher for real repositories | 5 | A fake GitHub API receives one branch and one draft PR with real paths. Lost response, moved base and changed candidate are covered. |
| 7 | Appliance execution | 5 | The worker reaches Docker through the trusted manager. API, webhook, Developer and verifier cannot. Restart mid-run reconciles or quarantines. The owner sets a budget. |
| 8 | Retry, reassignment and cancel | 5 | No path switches providers automatically. Unknown stop blocks new work. Usage settles once. |
| 9 | Model channel and Codex | 7, 8 | Offline contract first, then approved native text and Developer runs, including cancellation. |
| 10 | Claude Code | 9 | The same contract passes in a clean ARM64 container. |
| 11 | Antigravity CLI | 9 | A separate adapter passes, or the profile stays disabled with a clear reason. |
| 12 | OpenCode | 9 | The pinned adapter passes again in the release image. |
| 13 | Live acceptance | 6, 9 | An approved issue in the disposable repository becomes one real draft PR with matching evidence. |

Slices 6, 7 and 8 can proceed in any order after slice 5. Slice 13 can run with
Codex and a reviewer that uses a different verified model, then repeat as more
providers pass. The v1 plan estimates 5–7 focused days for L3. Provider
isolation is the largest uncertainty, so review the estimate after slice 5.

L3 uses the existing approval and publication API with an owner token. The full
approval, diff and run screens belong to L4.

## Slice 1: execution profile (#94)

In Workspace, select an active linked project and open **Execution profile**.
The form starts with suggested values. They become active only after the owner
approves and saves them.

| Setting | Rule |
| --- | --- |
| Go version | Full version, for example `1.27.5` |
| Module directory | One path inside the repository; `.` is the root |
| Checks | 1–8 `go test`, `go vet` or `go build` commands, at least one `go test`. Each names a local package such as `./...` |
| Check flags | `-tags` for all; `-race` for test and build; `-short`, `-v`, `-count` and `-run` for test. Write values as `-count=1` |
| Allowed paths | Files or directories inside the module that a candidate may change |
| Denied paths | Exceptions inside the allowed paths |
| Limits | Files, bytes, check time, memory, processes and repairs, within sandbox bounds |

Workspace shows the main limits and keeps the saved values. The API can change
them. The server adds the repository ID and target branch from the project
binding, and the browser cannot set them. CI configuration, Git metadata and
common credential files are always protected, even when `.` is allowed.
Enforcement on candidate files comes with slice 5.

`GET` and `POST /v1/ui/workspace/projects/{project_id}/execution-profile` need
the owner session. Saving also needs CSRF, an idempotency key and
`expected_revision`. Invalid settings return HTTP 422 with a reason. A stale
revision or a run in `PUBLISHING` returns HTTP 409.

The profile is stored in the project's policy version, so no migration is
needed. Each run keeps the policy version from its intake, and every approval
already checks that policy digest. As a result:

- Saving a changed profile moves waiting runs to `NEEDS_HUMAN` with
  `POLICY_CHANGED` and requests cancellation of active runs.
- Saving equal settings adds no revision and stops nothing.
- Team settings updates keep the profile.
- A task accepted before the profile stays handoff only.

Run status and Workspace history show `fixture`, `repository` or `handoff`.
`repository` means that the run is bound to a profile. The appliance worker
still hands every run to a person.

A profile alone cannot start execution. For the offline verifier, set the optional
verifier image ID as described in slice 3.

Run the offline database test with a disposable schema:

```sh
TEST_CASE=execution-profile TEST_DATABASE_URL='your-local-test-connection' \
  TEST_PG_CONTAINER=your-postgres-container sh scripts/test-postgres.sh
```

## Slice 2: trusted checkout (#96)

`internal/checkout` exports the base commit of one run for later sandbox work.
The offline verifier accepts this export as input. The appliance worker stays
handoff-only.

1. The run's own policy version supplies the profile. Checkout refuses a run
   that has no profile, is stopped or cancelled, or is bound to an older policy.
2. The project's read App installation gives access. A public repository linked
   without an App uses the owner's GitHub sign-in. One never replaces the other.
3. The commit must be reachable from the target branch, and GitHub must return
   the same commit and tree IDs.
4. The full file list is checked before any file is downloaded.
5. One archive is downloaded. The GitHub token goes to `api.github.com` only,
   and the redirect must lead to `codeload.github.com`.
6. Every file must match its Git object ID. A missing, extra or changed file
   refuses the whole export.
7. Run, policy and project access are read again before the result is returned.

The result has regular files, the names of executable files, omitted links and
a SHA-256 digest. It stays in memory and has no `.git` directory or GitHub token.

| Content | Result |
| --- | --- |
| Submodule or Git LFS pointer | Refused |
| Link that leaves the repository | Refused |
| Link inside the repository | Listed, not exported |
| Path that the sandbox forbids, such as `.env`, `credentials` or `auth.json` | Refused, also when it is a harmless directory name |
| File changed by `export-ignore`, `export-subst` or line-ending attributes | Refused |
| More files or bytes than the limit | Refused |

Each refusal names the path or limit. Checkout uses the smaller of the profile
limit and the sandbox bound. The sandbox accepts 8 MiB of input and 2048 files
and directories together, so a higher profile value has no effect yet. The
suggested byte limit is now 8 MiB. Slice 3 measures real repositories before
any bound changes.

Unit tests use a fake GitHub transport. The database test covers run, policy,
role and access checks:

```sh
TEST_CASE=checkout TEST_DATABASE_URL='your-local-test-connection' \
  TEST_PG_CONTAINER=your-postgres-container sh scripts/test-postgres.sh
```

## Slice 3: offline Go verifier (#98)

Set **Verifier image ID** on the owner-approved execution profile to the
`sha256:` ID of a locally available verifier image built from
`deployments/verifier.Dockerfile`. Earlier profiles remain valid for handoff
and checkout. The verifier requires an image pin and checks the actual Go
version before running a check.

`goverify.Preparer` uses an absolute path to a trusted Go binary and an
operator-provisioned local Go proxy mirror. Only the pinned checkout's
`go.mod` and `go.sum` go into dependency preparation. The preparer verifies
available modules with the Go tool, rejects replacement directives and
refuses changes to either manifest. It binds the dependency digest to the
checkout and profile. The mirror currently needs the artifacts named by the
requested checksums, including historical entries in `go.sum`. This slice
does not provision the mirror over the network.

`goverify.Verifier` runs the approved argument lists in disposable
RunnerManager containers with networking disabled. The local proxy snapshot
is read from inside the sandbox. Checks distinguish test failures, build
failures, missing dependencies and timeouts. An unconfirmed stop remains a
RunnerManager quarantine. This slice validates the offline component
contracts, and appliance execution remains handoff-only.

To run the isolated acceptance test using a cached image:

```sh
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  go test -race ./internal/goverify -count=1 -v
```

## Slice 4: plan, acceptance bundle and base proof (#100)

The offline acceptance service receives the pinned workspace and a proposed
plan. The plan digest binds the run, project, base, workspace, policy, approved
execution profile, named test paths and expected failure. A separate bundle
digest binds the plan to the exact test bytes. A plan and bundle can be
prepared for owner review before any verification takes place.

The checkout and approval guards require current access and approved plan and
test digests from the task owner. The service checks approvals before
preparation, before each verification phase and before returning a successful
proof. Frozen tests are additional Go test files in a single package. The
verifier compiles them from a read-only overlay in RunnerManager.

The existing profile checks must pass on the unchanged base. A second check
runs only the approved test and requires that exact named test to fail at the
approved test file with `GAO_REGRESSION: <approved reason>`. A green base,
an unexpected assertion, build failure, missing dependency, timeout or
unknown stop cannot prove the regression. Evidence binds both checks and the
dependency digest to the original base and bundle.

This slice provides an offline proof component and uses the existing owner
approval records. Runtime proposal authoring, candidate editing and appliance
execution remain separate. The worker remains handoff-only.

```sh
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  go test -race ./internal/acceptance -count=1 -v
```

## Slice 5: candidate, review and repair (#102)

The offline candidate service starts from a successful base proof and checks
that owner approvals remain current. The plan names the exact paths the
Developer may change within the profile's allowed paths. The service compares
the resulting workspace to the pinned base and refuses protected paths,
module manifest edits, executable edits, symlink paths, and test file edits.
Candidate evidence binds the workspace digest to the base proof, approved
profile and frozen bundle.

RunnerManager runs the profile checks and the same frozen regression
independently against each candidate. Verification requires the named
regression test to actually run and pass. The Reviewer sees a snapshot and
can only return a verdict tied to its digest. A stale verdict or an
unconfirmed stop blocks the result.

The profile's repair limit counts additional proposals after the initial
attempt. A repair must produce a different candidate, and every repaired
candidate is reverified before review. Zero allows only the first attempt.
The offline service keeps attempt accounting within one invocation. Durable
orchestration, live agent integration and publication remain later work.
The appliance worker remains handoff-only.

```sh
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  go test -race ./internal/acceptance -run '^TestDockerCandidateWorkflow$' -count=1 -v
```

## Slice 6: trusted draft publication (#104)

The trusted publisher stages the verified candidate and its exact file edits
in PostgreSQL. The existing owner approval gate must authorize its candidate
digest before publication. The publisher checks the current policy, approvals,
linked repository ID, target branch and separate GitHub publish App grant.

The publisher creates a commit from the pinned base tree using the real paths,
including explicit deletions. Each run reserves one branch. Retries confirm
the branch head and reconcile the matching draft by repository, head, base
and commit. A durable record marks the intent before sending the create
request. If its outcome is ambiguous and GitHub has yet to show the matching
PR, the publisher waits for reconciliation. It never sends a second create
request for that operation. A moved base or changed branch/PR head requires
owner review.

This slice exercises the trusted service offline with a mocked GitHub API.
The appliance worker stays handoff-only. Live publication and wiring the
service into appliance execution remain separate.

```sh
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  TEST_CASE=draft-publisher TEST_DATABASE_URL='your-local-test-connection' \
  TEST_PG_CONTAINER=your-postgres-container sh scripts/test-postgres.sh
```

## Slice 7: opt-in appliance RunnerManager recovery (#106)

The default Compose file keeps the appliance worker in handoff-only mode
without Docker engine access. The RunnerManager overlay adds a separate
trusted recovery worker. Its Docker socket and journal volume are exclusive
to that service. It has no database, API credentials or network interface for
external calls. The recovery-only profile reconciles existing journal entries. The separate
dispatch overlay below admits the supported offline fixture with a budget.

To enable recovery on Docker Desktop, set these values in the private
`.env` and select the extra Compose file and the `runner` profile:

- `GAO_RUNNER_DOCKER_SOCKET` is the engine socket path visible to Compose. Docker Desktop uses
  `/var/run/docker.sock` for the bind in this configuration.
- `GAO_RUNNER_VERIFIER_IMAGE` is the full `sha256:` ID of the trusted local image.

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml \
  -f deployments/appliance-runner.compose.yaml --profile runner up -d --build
```

The Docker socket delegates control of the engine to the recovery worker.
Only enable the overlay on a trusted local machine. Isolated workload
containers remain under the RunnerManager policies and receive no socket.
On restart the worker checks its persistent journal and reconciles only the
container identity recorded for each job. It preserves quarantine if stop
cannot be confirmed and can check again when the engine becomes available.
A recovery attempt never repeats the original workload.

For offline restart and quarantine tests, set the two values above plus a
locally cached digest-pinned BusyBox image in `SANDBOX_TEST_IMAGE`, then run
`bash scripts/test-appliance-runner.sh`. The script uses a disposable Compose
project and cleans up its fixtures.

## Slice 7b: budgeted appliance dispatch (#109)

The default appliance stays handoff-only. To enable offline dispatch, set
`GAO_APPLIANCE_DISPATCH_ENABLED=true` and the socket and pinned image values
described above. Select both overlays with the `runner` profile:

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml \
  -f deployments/appliance-runner.compose.yaml \
  -f deployments/appliance-dispatch.compose.yaml --profile runner up -d --build
```

The overlay replaces the handoff loop with the trusted dispatch worker.
Only that worker has Docker access. It connects to PostgreSQL over a private
shared Unix socket with peer authentication. PostgreSQL still has no TCP
listener, and isolated job containers receive neither socket.

An authenticated local owner sets the project's budget through
`POST /v1/ui/workspace/projects/{project_id}/dispatch-budget`, with the owner
session cookie, the same-origin CSRF header and an idempotency key. The JSON
body supplies `limit_units`. A limit below settled plus reserved units is
rejected. New projects start with zero units.

The opt-in worker supports the synthetic `duplicate-credit-v1` fixture.
Other tasks go to human handling without a budget charge. Planning, base verification and candidate verification each claim one unit.
Before starting either sandbox, the worker checks the reservation, lease,
current policy and matching owner approval and records a stable submission
identity. Candidate verification also requires a successful base proof from
the same image and the frozen test approval. The result returns to human
handling. It grants no publish permission.

A restarted worker fences expired claims and reconciles the RunnerManager
journal. An ambiguous attempt retains its reservation. Recovery never
reissues the original submission, including if execution stopped between
recording intent and handing the job to Docker. General repository dispatch
and live providers remain separate.

```sh
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  TEST_CASE=appliance-dispatch TEST_DATABASE_URL='your-local-test-connection' \
  TEST_PG_CONTAINER=your-postgres-container sh scripts/test-postgres.sh
```

## Slice 8: owner-controlled run recovery (#111)

Use `POST /v1/ui/workspace/projects/{project_id}/runs/{run_id}/recovery` with
the owner session, the same-origin CSRF header and an `Idempotency-Key`.
Send `action` set to `retry`, `reassign`, or `cancel`, and
`expected_version` from the current run status. For reassignment, send a
complete `role_assignments` list that passes the assigned CLI role rules.
The response returns the resulting `run_id`. Reusing a successful key with
the same input returns that ID.

Retry and reassignment create a new run on the same task, with the pinned
base and current policy binding. Plan, test, candidate and publish approvals
must be obtained for the new run. Reassignment snapshots its role choices
on the new run. Appliance dispatch still handles only the supported offline
fixture, so CLI assignments are handed off unless an appropriate worker is
explicitly configured. The default appliance remains handoff-only.

Quarantined appliance runs remain held until the trusted worker reconciles
the exact job identity in its persistent RunnerManager journal. After proof,
`recovery_stop_confirmed_at` and a new state version are available on run
status. The owner action then releases the held slot and settles the old
reservation once. Missing or ambiguous journals keep quarantine. The owner
API accepts no stop proof from the client. Attempts with unresolved live
operations or publication operations are blocked from this workflow.

Run the offline PostgreSQL acceptance checks using the isolated test
runner with `TEST_CASE=owner-recovery`.

## Slice 9a: offline model channel and Codex contracts (#114)

The trusted fixture runner opens a model channel for one run, role, profile
and model. Its only destination is a numeric loopback origin with the fixed
fixture route `POST /contract/v1/generate`. The route is an emulator protocol.
The broker supplies a synthetic bearer token, ignores proxy settings and
rejects redirects. The emulator receives bounded request data. The sandbox
receives neither the token nor a network route. No native CLI is launched.

Provide a private, already provisioned journal directory in trusted state when
opening the channel. Each run and role reserves its identity durably before
the first call. Restart cannot reopen that identity or reset its allowance,
even if no response was recorded. Call count, request size, response size and
elapsed time are capped. Ambiguous upstream responses or cancellations mark
the exchange as unconfirmed and pause the channel. The fixture records only
reported usage and does not infer provider cost or tokens.

- **Text:** the fixture emits Codex JSONL. The adapter checks the selected role
  and profile, rejects tool and file-change events, and accepts a single
  complete text turn. This adapter owns no repository or tool executor.
- **Developer:** the fixture proposes bytes for `credit.go`. The trusted
  worker passes them as data to a fixed command in the network-disabled
  RunnerManager sandbox. The adapter rejects other file changes and withholds
  candidate bytes on unconfirmed stop. An independent Go verifier proves the
  expected base failure and checks the candidate with frozen tests.

The default appliance remains handoff-only. The offline contracts do not
activate a provider in the appliance. A production egress channel, native
Codex tool denial and authentication on a pinned image still require their
own verification. Native calls require separate owner approval.

```sh
go test -race ./internal/provider/modelchannel ./internal/provider/codex -count=1
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  go test -race ./internal/provider/codex -run '^TestDockerOfflineCodexContract$' -count=1
```

## Slice 9b: native Codex ARM64 probe (#118)

The opt-in probe uses the official Linux ARM64 build of Codex CLI 0.180.0
and checks the published SHA-256 of the archive. Download the public
`codex-npm-linux-arm64-0.180.0.tgz` release artifact before running the test.
The probe starts Codex as an unprivileged user on a read-only Docker image
with `--network none`, no host credentials, and bounded scratch space. A
synthetic Responses API stream listens on the container's loopback interface.
The probe uses the documented custom provider configuration with retries
disabled.

```sh
CODEX_ARM64_ARCHIVE=/path/to/codex-npm-linux-arm64-0.180.0.tgz \
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  sh scripts/test-codex-native.sh
```

Observed on Docker Desktop ARM64:

- The pinned executable started and both modes completed two exchanges against
  the local Responses fixture.
- Text with `read-only` and `shell_tool` disabled rejected the injected shell
  call and preserved the workspace. Its tool catalog still advertised
  `message_user`, `view_image` and `goals`. The no-tools gate failed.
- Developer with `workspace-write` attempted the fixture command, but
  Bubblewrap could not create a namespace inside the unprivileged container.
  The candidate stayed unchanged and the candidate gate failed.

The probe exits nonzero when a contract fails. Native Codex remains disabled.
Appliance defaults to handoff-only. Account authentication, live calls and
production egress remain separate from this probe.

- [Official release and artifact](https://github.com/openai/codex/releases/tag/rust-v0.180.0)
- [Codex custom provider configuration](https://developers.openai.com/codex/config-reference)

## Slice 9b follow-up: Text tool denial and Bubblewrap (#120)

The Text probe for 0.180.0 disables `shell_tool`, `view_image`, `goals`,
and `send_message_to_user_async`, and sets
`tools.experimental_request_user_input.enabled=false`. The offline Responses
fixture requires an empty tool catalog and an explicit unsupported-call result
for the injected shell request. The probe also checks that the workspace
remains unchanged. This configuration is confined to the test harness.

The Developer probe retains `workspace-write` and all Docker isolation
settings. Bubblewrap remains blocked. An unprivileged `unshare --user` control
in the same container returns `Operation not permitted`. In the observed
Docker Desktop environment, `user.max_user_namespaces` was 31880,
`kernel.unprivileged_userns_clone` was 1, seccomp filtering and
`NoNewPrivs` were enabled, and effective capabilities were empty. The control
establishes the denial under the current container policy. It does not
isolate the specific kernel or runtime rule responsible. The Developer
candidate gate still fails, and native dispatch remains disabled.

The script runs both probes by default. Set `GAO_CODEX_PROBE_CASE=text` or
`GAO_CODEX_PROBE_CASE=developer` to reproduce one check independently.

- [Pinned Codex source](https://github.com/openai/codex/tree/rust-v0.180.0)
- [Docker default seccomp policy](https://docs.docker.com/engine/security/seccomp/)

### Codex App Server adapter (#120)

Codex 0.180.0 App Server accepts a per-turn `externalSandbox` policy, so it does
not start Bubblewrap. The Docker container stays the only sandbox and its
settings are unchanged. `agent-bridge` runs inside the image, drives one turn
over stdio and emits the shared events from
[ADR 0001](adr/0001-agent-runtime-contract.md). The offline image also contains
`codex-offline-fixture`, a synthetic Responses server on loopback.

```sh
GAO_CODEX_PROBE_CASE=managed \
CODEX_ARM64_ARCHIVE=/path/to/codex-npm-linux-arm64-0.180.0.tgz \
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  sh scripts/test-codex-native.sh
```

This builds a disposable image and runs the shared conformance suite, a restart
test and the candidate workflow: base proof, native edits to several files,
independent verification, one repair and review. Results are in the
[runtime plan](multi-provider-agent-runtime.md#r2-evidence-codex-app-server-120).

The `developer` case is the CLI control. It still fails at Bubblewrap and must
not be skipped or reported as fixed.

## Offline App Server appliance integration (#126)

The default Compose appliance remains handoff-only. For the offline App Server
fixture, build the pinned Linux ARM64 fixture image from the public checksum-
verified archive using the same script as the native probe:

```sh
CODEX_ARM64_ARCHIVE=/path/to/codex-npm-linux-arm64-0.180.0.tgz \
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
GAO_CODEX_PROBE_CASE=appliance-image sh scripts/test-codex-native.sh
```

Set `GAO_APPLIANCE_CODEX_OFFLINE_IMAGE` to the printed image ID and use the
explicit budgeted dispatch overlays and opt-in from slice 7b. For the project,
set the versioned policy before creating the fixture task, using the normal
project settings API with `enabled_profiles` containing both `fixture` and
`codex-app-server-offline`. This profile accepts only the synthetic
`duplicate-credit-v1` fixture with an empty runtime field. Policy mismatch
goes to handoff without consuming budget. The appliance itself and the
workload receive no engine socket from this profile. Only the opt-in worker
can launch containers.

The original three claim units cover planning, base verification and the
implementation slice. The implementation slice reserves one unit before
starting App Server and includes a separate verifier job. Both submissions
have their own durable identity. The run remains bound to the policy,
approval digests and pinned Developer/verifier images. App Server receives
only the fixture inputs and the image's synthetic model, not an account or a
general repository. The worker checks the scope of the change; it no longer
compares it with a known answer. Frozen tests run in the independent
verifier. Verified fixture results return to human review without publish
eligibility. On restart an ambiguous job is never replayed. Confirmation
from the durable journal leaves the reservation held until owner recovery.

Set the pinned image variable while running `TEST_CASE=appliance-dispatch`
against a disposable PostgreSQL schema to exercise real ARM64 App Server
dispatch, budget denial, cancellation and restart reconciliation. The
`managed` case covers a crash during a model request. Images built before the
adapter contain no bridge; rebuild them with `appliance-image`.

## Slice 9c: offline direct API Developer (#122)

The PoC uses the existing acceptance service with a Developer adapter that
sends a tool-free JSON Schema request to a loopback Responses API fixture.
The channel binds the run, Developer role, profile and model, caps requests
and bytes, and refuses to reopen a run role after restart. The prompt includes
the pinned base, plan and current input digests, plus approved editable files.
Frozen tests stay with the verifier. The model proposes replacements as data.
Go enforces the approved paths and builds the candidate. The independent
Docker ARM64 verifier runs the frozen regression on base and candidate.

The suite covers successful two-file changes, frozen and out-of-scope edits,
unexpected tool calls, stale approval, wrong run binding, zero call allowance,
and a timeout after submission. Timeout retains the unconfirmed-stop signal
and the durable channel reservation. The PoC uses the channel call allowance;
it does not integrate account billing or appliance budget accounting. Native
dispatch and the default handoff-only appliance are unaffected. The endpoint
is a local fixture and needs no live model or credentials.

```sh
GAO_VERIFIER_TEST_IMAGE="$(docker image inspect go-agent-verifier:go1.27.5 --format '{{.Id}}')" \
  go test -race ./internal/acceptance -run '^TestDockerDirectAPIDeveloper$' -count=1 -v
```

## Owner decisions

| Decision | Needed before | Recommendation |
| --- | --- | --- |
| Give the appliance worker access to the Docker engine | Slice 7 | Approve for the worker process only. Docker access is close to full control of the Docker Desktop VM. |
| Codex authentication in a container: account login or API key | Slice 9 | Decide after checking current official documentation and terms. |
| Call, time and spending limits for native tests | Slice 9 | Set a separate limit for each provider. |
| Disposable repository with an issue and publish App installation | Slice 13 | Use a small Go module with no secrets and protected `main`. |
| Release scope if a provider cannot pass | After slices 9–12 | Ship with it disabled only by explicit owner decision. |

## Verification

Every code slice runs:

```sh
gofmt -l .
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

Slices that touch PostgreSQL, Docker or web also run the related opt-in checks.
New database tests use `agent_orchestrator_test_*` schemas only. Record offline,
native and live results separately. A passing emulator does not prove a provider,
and a mocked pull request does not prove publication.

L3 closes only after the live acceptance record names the main commit, image
digests, provider versions, issue, draft PR, check results and cleanup.

## Related documents

- [Workflow and gates](workflow.md)
- [Security and operations](security.md)
- [RunnerManager](runner-manager.md)
- [Assigned worker](assigned-worker.md)
- [CLI providers](cli-providers.md)
- [Task role assignments](task-role-assignments.md)
- [L2 workspace and connections](l2-workspace-connections.md)
