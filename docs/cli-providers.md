# Local CLI provider adapters and agent hierarchy — issue #41

## Scope and verified state

PR #40 is merged as `472ff51`. This work now includes protocol adapters,
immutable role routing, a native text CLI executor, sandboxed Developer executor,
per-task API/worker wiring and PostgreSQL/Docker offline full-flow checks.
See [assigned worker guide](assigned-worker.md) for the current implementation,
verified Claude probe and explicit native Codex/Gemini limits. The initial offline
protocol history below does not imply every native runtime is enabled.

Local discovery:

- OpenCode exists at `/opt/homebrew/bin/opencode`; existing adapter pins 2.5.1.
- `codex --version` reports `codex-cli 0.180.0-alpha.5.1`; `codex exec --help`
  confirmed the argument flags used by the new command builder. No model invoked.
- `claude` is outside PATH but was later found and verified at 2.1.358; Gemini
  remains absent from PATH. Their adapters use documented
  JSON contracts; Gemini native capability remains unverified. Claude native
  capabilities were subsequently checked against installed 2.1.358. No absent
  binary is guessed or enabled by default. The executor must verify the exact supplied pin
  and supported flags before reporting ready.

## Runtime, model and role are separate

OpenCode is a coding runtime/CLI, not an LLM. `opencode` / `claude` / `codex` /
`gemini` select runtime implementations. `anthropic` / `openai` / `google` identify
model providers. A stable named agent profile identifies delegated responsibility,
not a specific model or a permission to spend. Model IDs are explicit trusted
configuration; example IDs are placeholders, never a claim that a model exists.

```text
Trusted project policy + owner-approved operation snapshot
  → profile (name, primary/subagent, priority, role allowlist)
  → ordered runtime/model bindings + pre-submission readiness
  → immutable selection digest
  → durable operation reservation + approval/configuration evidence
  → text-only CLI adapter → trusted executor → normalized result
  → independent verifier / owner approval / separate publisher
```

| Layer | Owns |
|---|---|
| `internal/provider/opencode` | Existing pinned live fixture adapter |
| `internal/provider/claude` | Print JSON arguments and successful result decoding |
| `internal/provider/codex` | Exec JSONL arguments, single-thread/turn normalization; rejects tool items |
| `internal/provider/gemini` | Headless JSON arguments/settings and response/stats decoding |
| `internal/provider/cli` | Text-only executor requirement, deadlines, output caps, unknown-stop errors |
| `internal/provider/routing` | Immutable profile policy, role/delegation checks, preflight-only fallback |

## Hierarchy and permissions

`configs/agent-providers.example.json` illustrates the trusted policy shape. It is
not loaded by the worker and contains no credential or account configuration.

- Primary profile: default priority 100; explicitly permitted planner, test-author,
  developer and reviewer roles; may delegate only if granted `delegate`.
- Subagent: default priority 50; explicit role allowlist; requires a primary parent
  that can delegate and is itself permitted that role. Nested delegation is denied.
- Delegated dispatch priority inherits the higher parent priority while the
  subagent's configured priority and permissions stay unchanged.
- Text roles use `generate_text`; isolated Developer dispatch additionally requires
  the explicit `develop_in_sandbox` capability. `approve`, `publish`, tool execution
  and secret access are rejected as profile permissions. Humans/control-plane
  services retain these responsibilities. The text adapter cannot produce a Developer run; the assigned worker uses a
  separate isolated, file-producing Docker executor for that role.

This policy is called by trusted orchestration code, not by an untrusted HTTP
client or model response. Parent profile IDs are not authentication. The assigned worker validates project/system profile scope, including parents,
and preserves the existing membership and quota gates. These logical parent IDs
do not represent separate authenticated users. No project authorization is replaced.

## Fallback and approval evidence

`routing.New` freezes the profile policy; later caller slice edits cannot widen
permissions. `Select` validates role/parent, then checks runtime readiness in
explicit binding order. Only `cli.ErrUnavailable` permits trying the next binding.
Containment/configuration errors and cancellation block selection.

A selection records runtime, exact version, model, mode, role, parent and effective
priority. `PolicyDigest` binds the profile policy; `SelectionDigest` additionally
binds the chosen runtime version/model. Persist that exact selection with the
operation and approval/config snapshot **before** submission. Changes require
new approvals; the current OpenCode-specific workflow digest must not be reused.

Once selected, `Selection.Generate` calls exactly one provider. It rejects a
modified profile and never switches providers after submission, even on an error
with confirmed local stop: provider billing, native retries and side effects may
remain ambiguous. Unknown stop returns a quarantine error; do not release quota,
reuse workspaces or declare CANCELLED. Provider output cannot authorize fallback.

Selection is not journaled automatically. The assigned worker now binds that selection into the persisted workflow
configuration, approvals and operation evidence; see the assigned worker guide. Native session
observation must be durable before enabling recovery; Gemini JSON mode does not
promise a session ID and the adapter never invents one.

## Trusted executor requirements

The `cli.Executor` interface is a consumer boundary, not a security attestation.
A concrete native executor is now provided for the verified text-only contracts;
Codex native text execution still fails closed.
Its implementation must be trusted, tested control-plane code that:

1. Checks the pinned binary/version/capabilities locally in `Preflight`, without
   submitting a prompt. Rechecks containment before Execute; no environment-based
   endpoint override, arbitrary user/project config, MCP, hooks, extensions or
   plugins can widen rights.
2. Uses a fresh private workspace/home and explicit minimal credential mechanism;
   no repository, database, publisher token, Docker socket or general host access.
   No prompt may become argv/shell text; stdin carries it.
3. Enforces text-only behavior before tool execution, not just by detecting a
   tool event after it ran. Claude's tool flags and Gemini's settings are defense
   in depth. Codex read-only/web-disabled/no-subagent flags alone do not meet this
   requirement. **Native Codex stays unavailable; no unsafe fallback launcher is enabled.**
4. Applies context/deadline, output bounds, process-group teardown and quarantine.
   The native text helper relies on the verified CLI no-tools contract; it does
   not provide Docker CPU/RAM/PID or network-egress isolation. Those stronger
   controls apply to the separate Developer/test sandbox. It must not log
   prompts, raw errors or credentials. Unknown shutdown remains `Stopped:false`.

The shared adapter bounds prompt (64 KiB), output envelope (1 MiB), final text
(32 KiB), readiness (5 seconds) and request (at most 2 minutes). It preserves raw
provider-reported usage without inventing tokens remaining, cost or reset quotas.
CLI stream reasoning items are discarded; only final agent text is returned.

## Run offline

```sh
go run ./cmd/provider-demo -provider claude
go run ./cmd/provider-demo -provider codex
go run ./cmd/provider-demo -provider gemini
```

Each command uses a synthetic executor, simulates OpenCode being unavailable,
selects the requested adapter and prints `offline:true` plus selection evidence.
No native CLI or child process is launched. Fixture `Stopped:true` is not evidence
of native process termination. The command is a protocol/policy entry point,
not a live runtime test.

## Official contract references

- [Claude Code CLI](https://code.claude.com/docs/en/cli-reference): print JSON,
  explicit built-in/MCP tool restrictions and settings-source controls. Current
  documentation does not prove any absent installed binary supports those flags.
- [Codex non-interactive mode](https://learn.chatgpt.com/docs/non-interactive-mode):
  exec JSONL events, ephemeral sessions and configuration isolation; the installed
  help was checked separately.
- [Gemini headless output](https://geminicli.com/docs/cli/headless/) and
  [configuration](https://geminicli.com/docs/reference/configuration/): response/
  stats/error envelope and built-in-tool allowlist. Settings alone are not an
  external containment boundary.

## Remaining live acceptance

- Install/pin and inspect Claude/Gemini contracts without altering owner accounts.
- Implement and independently verify text-only credential isolation and native
  session/termination behavior for each CLI. Existing #35 is not fixed here.
- Bind persisted selected runtime/model/version into config and approval digests,
  reservations, cancellation/recovery journal and API proposals before worker use.
- Obtain separate live-call approval/budget, then test only synthetic fixtures.
- Keep independent frozen verification, reviewer isolation and publisher separation.

## Executed validation

- `go test -race ./internal/provider/cli ./internal/provider/claude ./internal/provider/codex ./internal/provider/gemini ./internal/provider/routing -count=1`: passed.
- `go test ./... -count=1`: passed during this slice.
- `go vet ./...`: passed.
- `go test -race ./... -count=1`: new CLI/routing packages passed; full suite
  failed in existing `TestSessionObserverFailureStopsRuntime` (issue #35):
  `Stopped:false`, process-group stop unconfirmed / synthetic journal unavailable.
  No OpenCode source, assertion or acceptance snapshot was changed/skipped.
- All three `go run ./cmd/provider-demo -provider ...` commands passed with
  `offline:true` and a synthetic result. No native process stop is claimed.
- `git diff --check`: passed. No dependency, migration or UI change.

Native CLI execution/cancellation, account access, paid calls and worker fallback
were not tested or enabled. Full repository validation is not green because of
#35. This is protocol/policy progress, not completion of the live acceptance list.

## Owner clarification: roles may vary by task

The owner supplied the six basic roles and confirmed Codex may draft PR content
but Go must perform publication after approval. The additional task-assignment
boundary distinguishes model text, isolated Developer runtime, Docker Test Executor
and Go Publisher. Exact task-selected providers cannot silently fall back, and
`publication_author` is optional text-only work. See
[per-task role assignments](task-role-assignments.md). Native Developer runtime
execution is not implemented by the text-only CLI adapter.

After the owner's per-task role clarification, the latest full unit run hit #35
while the latest full race run passed. New agent/routing checks and vet passed;
see [role validation evidence](task-role-assignments.md). These are distinct runs,
not a claim that the intermittent OpenCode failure is fixed.

Current execution and follow-up evidence: [assigned worker](assigned-worker.md).
