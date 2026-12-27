# Assigned CLI worker and offline full flow — issue #41

This extends the initial protocol/policy slice with process execution and the
existing PostgreSQL/API workflow. The supported repository remains the synthetic
`duplicate-credit-v1` fixture, not arbitrary project code.

## Implemented path

- Task intake accepts `runtime: "assigned-cli"`, `assignment_revision` and
  `role_assignments`. A project lead is required to assign roles in team mode;
  developers/viewers cannot widen the runtime/profile policy. The immutable
  intake payload participates in the existing idempotency digest.
- Worker binds the template to the actual task/project IDs, freezes its snapshot
  and resolves each exact allowed binding. Changing a binding, profile, runtime
  version, developer command/support files/image or effective policy changes the
  configuration digest. Existing approvals cannot silently authorize that change.
- Per-role selection metadata is exposed in the approval proposal and operation
  evidence. The existing fenced STARTED/completion journal, lease cancellation,
  quota reservation and unknown-operation quarantine apply to every stage.
- Developer uses a separate Docker file-producing executor. No CLI text output
  substitutes for it. Only `credit.go` may differ in the exported candidate;
  no acceptance files, credentials, host repository or Docker socket are given
  to the Developer. Network is disabled and CPU/RAM/PID/time limits are checked
  by the existing RunnerManager.
- Docker independently proves the duplicate-credit regression on base and runs
  the same frozen checks on candidate. The pure-fixture AST/scope checks and
  read-only review gate remain mandatory.
- Optional Publication Author produces bounded title/body text. Go alone uses
  verified files, approved target/base/head and publisher credentials. Generated
  text never selects GitHub endpoints, branches, commits or commands.

Role assignments are currently supplied at intake. A manager UI/editor and
mid-run reassignment are not introduced. Renewed configuration requires a new
explicitly approved run; no in-place silent reassignment or post-submit fallback.

## Native text CLI executor

`internal/provider/cli.Native` uses a disposable private HOME and cwd, explicit
environment, stdin prompts, exact contract arguments, version/help preflight,
bounded stdout/stderr, deadline and process-group teardown. Local PID journals
contain no prompt, output or credentials. A confirmed stop removes the private
HOME; an unknown stop retains quarantine. Readiness failures with uncertain
termination also preserve the worker's quota/lease quarantine signal.

Claude uses the installed verified `--restricted`, `--safe-mode`, disabled
skills/commands/tools/MCP, denied permission prompts, no session persistence and
low effort flags. The installed help did not advertise `--max-turns`; no support
for that flag is assumed. Print mode has no enabled tools; deadlines/output caps
bound the invocation. Native internal provider retry counts/cost remain unknown
unless explicitly reported, and logical dispatch units are not money or tokens.

Gemini uses a private settings file with an empty built-in tool allowlist and
private system/default settings paths. It still requires an installed, pinned
CLI capability check before use; Gemini is not currently in this session's PATH.

Codex JSONL and offline process adapters are implemented. **Native Codex text-only
launch remains fail-closed**: read-only sandbox flags do not prove all tools are
disabled. Docker Developer execution is a separate path; the offline test uses a
controlled runtime emulator. A real online Developer requires an approved
credential proxy/runtime image integration; this code does not mount account
secrets or enable network in the Developer sandbox to make it work.

OpenCode remains available through its existing pinned generator and a new
no-model local version preflight. Its existing supervisor and #35 assertion are
not modified as a cancellation workaround.

## Reusing Claude authentication

Claude was found at:

```text
/Users/vucongthanh/.local/share/claude/ClaudeCode.app/Contents/MacOS/claude
2.1.358 (Claude Code)
```

Normal host `auth status` confirmed `claude.ai` login. The restricted tooling
context initially could not read keychain and incorrectly appeared logged out;
no new login was required. Copying account metadata alone into a fresh HOME did
not make the login usable.

The opt-in `claude_keychain` bridge reads only the existing Claude credential
item, trying the known CLI and owner-username account layouts. It forwards only
an unexpired access token in memory to the child's explicit environment; it
never exports refresh tokens, writes keychain or stores a token in the journal.
The bridge fails closed near expiry and does not refresh/change the owner login.
Credential errors/raw CLI output are not printed. File-based credentials can be
supplied only through explicit allowed destination/source mappings.

No account modification or secret was committed. All Developer/test containers
remain credential-free regardless of the text helper's authentication method.

## Probe a CLI

Default mode checks version/flags only and does not invoke a model:

```sh
go run ./cmd/cli-probe \
  -runtime claude \
  -binary /absolute/path/to/claude \
  -version '2.1.358 (Claude Code)' \
  -state-dir /absolute/private/probe-state
```

With explicit billing authorization, `-model haiku -claude-keychain -live` submits
a small fixed JSON probe using low effort, a 20-second request deadline and no
tools. A different provider/model/version needs its own verified configuration.
This command does not run the worker or publish anything.

## Run the offline full flow

Use the existing local PostgreSQL test database and digest-pinned verifier image:

```sh
TEST_CASE=assigned \
TEST_DATABASE_URL='postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable' \
TEST_PG_CONTAINER=postgres-db \
GAO_VERIFIER_TEST_IMAGE=sha256:ca1f1d34f42312105bad1169961bd416ca5b6b165ebc3fb5fdd62e026853bf46 \
sh scripts/test-postgres.sh
```

The script creates `agent_orchestrator_test_fullflow_*` schemas, applies migrations
only to those disposable schemas and drops them on success/failure. It never
runs fixtures in the application schema. CI's existing integration script now
includes the three assigned-role scenarios; remote CI has not run for this branch.

The tests build `cmd/cli-fixture` for the host and Docker image architecture. Text
roles run controlled subprocesses through each provider's real decoder; the
Developer emulator writes `credit.go` inside Docker. No native model is used in
these tests. Go tests actually run in the independent Docker verifier; GitHub is
an in-memory API fixture, including ambiguous publication reconciliation. A
mock PR URL is not an external repository write.

Scenarios cover:

1. Claude Planner/Reviewer, Gemini Test Author, Codex Developer/PR text, Docker
   Test Executor and Go Publisher, including idempotency, approvals, quota and
   tenant isolation.
2. Another task swaps Claude/Codex role assignments without changing role rules.
3. A changed assignment fails policy/config binding before another model stage.

## Configure the worker explicitly

`configs/assigned-cli-offline.example.json` is an editable synthetic example.
Build the host emulator with `go build -o /absolute/path/cli-fixture
./cmd/cli-fixture`; cross-build its Docker counterpart using the image's GOARCH,
`GOOS=linux CGO_ENABLED=0 go build -o /absolute/path/cli-fixture-linux
./cmd/cli-fixture`. Replace the example paths; the example is not live account
configuration. Model IDs there are `fixture-model` only.

```sh
DATABASE_URL='your-local-application-connection' go run ./cmd/worker \
  --worker-id local-assigned-worker \
  --assigned-cli-config /absolute/path/assigned-cli-config.json \
  --runner-state-dir /absolute/private/runner-state \
  --verifier-image sha256:your-locally-approved-image-digest
```

This is mutually exclusive with the existing worker modes. The application must
already have its tracked migrations applied normally; the task tests do not
migrate or seed it. Native runtime entries use exact `binary`/`version` pins,
optional explicit `credential_files`, and opt-in `claude_keychain`. OpenCode uses
`credential_home` and pin `opencode v2.5.1`. Developer `argv`/support files are
trusted configuration inside the pinned Docker image, never generated commands.
Do not replace the emulator with account-bearing images or widen sandbox network.

See [task assignment contracts](task-role-assignments.md),
[CLI routing](cli-providers.md), and the validation record below for limits.

## Validation record

Checks were run locally from branch `issue/41/local-cli-providers` with Go 1.27.5.
The Go commands used `GOMODCACHE=/private/tmp/go-agent-mod` and
`GOCACHE=/private/tmp/go-agent-build-cache`.

| Check | Observed result |
| --- | --- |
| `go test ./... -count=1` | Passed on the pre-PR review run. Earlier runs failed at intermittent `TestSessionObserverFailureStopsRuntime` (#35); this passing run does not resolve it. |
| `go test -race ./... -count=1` | Failed at the same intermittent stop-proof assertion (#35); not fixed by this work. |
| `go test -race ./internal/orchestration ./internal/provider/cli ./internal/provider/routing ./internal/workflow -count=1` | Passed after final binding/configuration changes. |
| `go test -race ./internal/provider/opencode -run '^TestPreflightNoSubmission$\|^TestAssignedAuthorizationPreservesLegacyRestriction$\|^TestGenerateTextOnlyContract$' -count=1` | Passed; legacy profile restriction and explicit assigned authorization both checked. |
| `go vet ./...` | Passed after final Go changes. |
| `TEST_CASE=assigned ... sh scripts/test-postgres.sh` | All three scenarios passed on PostgreSQL 16 and PostgreSQL 19.0. Docker executed frozen tests; GitHub was mocked. |
| `sh -n scripts/test-postgres.sh` and `git diff --check` | Passed. |
| Explicit `cli-probe -runtime claude -model haiku -claude-keychain -live ...` | Successful small real-model response, `stopped: true`; no worker task or publication. |

The PostgreSQL 19 run used an ephemeral local `postgres:19.0` container on port
55439. It was stopped after validation. Test-schema audits found no remaining
`agent_orchestrator_test_*` schemas, and no runner containers remained. No
application migration/schema was changed.

One early assigned full flow reached mock publication but failed the unchanged
final quota-tail assertion (`QUEUED` versus `NEEDS_HUMAN`). Subsequent runs passed
without a production quota fix. This is an unresolved observation in
[issue #42](https://github.com/vucongthanh92/go-agent-orchestrator/issues/42),
not evidence that the intermittent condition is fixed. The main baseline passed
one comparison run; the cause is not established. Assertions remain mandatory.

A separate deterministic bug introduced by new role metadata was fixed: JSONB
key reordering was incorrectly treated as configuration drift. Binding equality
now compares canonical JSON, with positive reorder and negative changed-content
regression tests. The approval/configuration gate was not removed.

Live validation is partial: the successful Claude probe does not establish a
real multi-provider coding full flow. Native Codex remains blocked, Gemini is
not installed in PATH, and online Developer credential-proxy/image integration
is outside the current offline acceptance. No external PR/push or account change
was performed. Initial Claude probes that failed did confirm process stop or
failed before model submission; actual provider billing was not inferred.
