# Multi-Provider Agent Runtime: ACP + Common Sandbox

**Repository:** vucongthanh92/go-agent-orchestrator  
**Status:** Architecture direction approved by the owner on 2027-01-01; implementation specification, not a claim of completed work.  
**Target:** Local Single-User v1, L3 slices 9–13.  
**Suggested repository path:** docs/multi-provider-agent-runtime.md  
**Baseline:** main 084759f5473b10af8425b82084aa8898a7af014a68b60a128d91ef6fa57bb2a5 (PR #121). Recheck main and current working tree before changing anything.

> Design decisions for R1 and R2 are in [ADR 0001](adr/0001-agent-runtime-contract.md).

## 1. Decision and scope

Adopt a provider-neutral Agent Runtime Interface, preferentially integrated through Agent Client Protocol (ACP), with a Common Sandbox Manager as the authoritative execution boundary. Retain native CLI adapters wherever an ACP adapter does not yet meet the contract. ACP is a transport/session protocol, not a sandbox, not a model API and not proof that all tools are mediated by the client.

The orchestrator must not depend on one provider's internal tool implementation, event schema, sandbox flags, or login mechanism. Providers may run different agent harnesses; each follows the same externally enforced safety, evidence, lifecycle and governance contract.

| Decision | Owner-approved direction / implementation constraint |
| --- | --- |
| Provider integration priority | Codex → Claude Code → Gemini via Antigravity CLI → OpenCode. Compatibility probes may be done earlier to validate the abstraction; they do not change activation priority. |
| Runtime transport | ACP preferred, native CLI supported; direct App Server may be an internal bridge; direct model APIs are a later extension. |
| Sandbox | One common lifecycle and policy interface, separate isolated environment per execution attempt. Docker first; MicroVM backend optional and separately evaluated later. |
| Host dependencies | Docker Desktop remains the only mandatory host dependency for the local appliance. Bundle pinned runtimes and required executable dependencies in Linux ARM64 images. |
| Failures | Human alone chooses retry, reassign or cancel after confirmed stop. No automatic provider/model/connection/transport fallback or API billing switch. |
| Native activation | Disabled by default. Offline conformance and separately approved credentialed acceptance must pass per runtime/version/role/backend before activation. |
| Workflow | Preserve checkout, immutable plan/test approvals, independent verification, review and publication gates; no automatic merge. |

**Do not** rewrite the scheduler, replace PostgreSQL, introduce Kubernetes, redesign the whole frontend, build a custom general-purpose agent framework, or migrate every existing adapter in one PR. This is an incremental L3 architecture refinement, not a new product milestone.

### Why this decision

Issue #120 exposed a dependency on a provider-owned inner Linux sandbox. A Docker container with restrictive security settings can prevent a nested namespace operation even though the outer runtime is functioning. Solving this with Codex-specific relaxed Docker settings would create a different security model for each provider. Standardize the responsibility boundary instead: the orchestrator owns isolation and the lifecycle; the runtime owns its reasoning/tool loop; the adapter declares and verifies compatibility. An agent may keep an additional internal sandbox if compatible. It must never be the only enforcement boundary.

## 2. Current evidence and code to preserve

Read AGENTS.md, docs/architecture.md, docs/workflow.md, docs/data-model.md, docs/security.md, docs/implementation-plan.md, docs/local-single-user-v1-plan.md and docs/l3-real-repository-workflow.md first. Follow repository issue/branch conventions and the L3 Wiki. Do not overwrite owner changes.

| Existing code / change | What is known |
| --- | --- |
| #105, #108, #110, #113 | Trusted publisher, RunnerManager journal/recovery, opt-in fixture dispatch with budgets, human retry/reassign/cancel. Reuse those boundaries and persistence. |
| internal/provider/codex/offline.go and offline_test.go (#117) | Offline emulator contract, Text and Developer roles; not native model access. |
| internal/provider/modelchannel/offline.go and offline_test.go (#117) | Loopback-only fixture channel, run/role/profile/model binding, finite calls/size/deadline, durable reservation against replay. Not a production provider proxy. |
| internal/runner/assigned.go | AssignedDeveloper uses SandboxExecutor and returns stop evidence; current fixture checks credit.go and frozen inputs. Retain the regression; generalize via existing L3 candidate and verifier contracts, not an unrestricted export. |
| internal/provider/codex/native_probe_test.go and scripts/test-codex-native.sh (#119, #121) | Native Codex CLI 0.180.0 Linux ARM64 deterministic synthetic Responses server; isolated offline Docker probe. |
| cmd/worker/appliance_dispatch.go, recovery.go; internal/store/postgres/appliance_dispatch.go, dispatch_budget.go, owner_run_recovery.go | Existing dispatch, reservation, lease fencing, stop/quarantine and recovery flow. |
| deployments/appliance-dispatch.compose.yaml | Explicit dispatch opt-in. The default appliance stays handoff-only. |

**Latest #120 status:** PR #121 merged. Offline Text passed with an empty effective model tool catalog; an injected exec_command was explicitly rejected and the workspace file was unchanged. Developer could not create the Bubblewrap namespace; an unprivileged unshare --user control also returned EPERM under unchanged container settings. The exact denying policy rule is not established. No native Developer candidate was produced. The combined probe correctly fails. Do not reopen the Text bug as if that result did not exist, or close #120 merely because Text passed. No live provider calls were made.

Source evidence: [#117](https://github.com/vucongthanh92/go-agent-orchestrator/pull/117), [#119](https://github.com/vucongthanh92/go-agent-orchestrator/pull/119), [#120](https://github.com/vucongthanh92/go-agent-orchestrator/issues/120), [#121](https://github.com/vucongthanh92/go-agent-orchestrator/pull/121), [merged Text result](https://github.com/vucongthanh92/go-agent-orchestrator/issues/120#issuecomment-8280204917).

## 3. Target architecture and trust boundaries

~~~mermaid
flowchart TD
  UI[Owner / Web UI] --> CP[Go control plane]
  CP --> DB[(PostgreSQL: state, approvals, budgets, evidence)]
  CP --> W[Trusted worker and runtime coordinator]
  W --> RI[Agent Runtime Interface]
  W --> SM[Common Sandbox Manager / existing RunnerManager]
  SM --> SB
  subgraph SB[Isolated environment: one attempt, one role]
    AD[ACP client bridge or native adapter]
    AD --> H[Pinned agent runtime / harness]
    H --> T[Role-scoped tools and workspace]
  end
  RI --> AD
  H --> CH[Restricted model channel]
  CH --> P[Selected approved provider only]
  SB --> EX[Trusted bounded candidate extraction]
  EX --> V[Independent network-disabled verifier]
  V --> RV[Read-only review]
  RV --> G{Owner approves exact candidate}
  G --> PUB[Trusted publisher: draft PR]
~~~

This is a logical diagram, not permission to expose host paths or the Docker API to an adapter. The trusted coordinator launches the adapter/runtime inside its assigned boundary, communicates over a bounded channel, and collects typed events. A host-side ACP client handling fs/terminal callbacks must route requests through the same sandbox-scoped executor; it must never execute an agent-requested shell command or file operation in the control plane.

### Responsibilities

- **Orchestrator:** owns state transitions, task assignment, policy, approvals, quota reservation and settlement, admission, reconciliation, audit and authorization.
- **Runtime adapter:** translates launch configuration, protocol messages, cancellation requests, output and observed usage. Normalizes events without discarding meaningful provider errors. Cannot grant authority, start another provider, decide a run is verified, or publish.
- **Common Sandbox Manager:** creates, inspects, stops and destroys the attempt environment; binds only approved input/workspace, applies policy and monitors limits. Extends existing trusted RunnerManager instead of adding another privileged daemon.
- **Model channel / connection broker:** independently scopes network and credentials to the explicitly selected connection/model/attempt. No generic Internet proxy. Synthetic channel remains the default for tests.
- **Verifier and Publisher:** remain separate trusted components. A fresh verifier executes frozen acceptance evidence; publishing requires its own grant and owner authorization.

Do not run the Go control-plane server, database or privileged manager in the untrusted workload. The sandbox must never receive Docker socket access. Treat repository code, ticket content, prompts, provider messages, extension configuration, test commands supplied by an agent and all candidate artifacts as untrusted.

## 4. Runtime contract (Go-facing design)

### 4.1 Separate provider, model, connection and runtime

A model is not a CLI. OpenCode, for example, is a harness that may use several underlying providers. Represent the concepts separately and map them to the current catalog/role-assignment schema after inspecting existing types.

| Entity | Minimum meaning |
| --- | --- |
| Provider | Stable vendor/backend identity; display name. |
| Model | Provider ID + exact model identifier; capabilities and availability, not inferred from name. |
| Connection | Auth mode, owner-approved credential reference (never plaintext), endpoint/tenant and status; model/connection compatibility. |
| Runtime profile | Harness ID, transport, pinned binary/adapter versions and digests, image digest, supported roles and capability evidence, sandbox backend and policy digest. |
| Role assignment | Project role, provider, model, connection and runtime profile. Different roles may choose different models. |
| Attempt binding | Immutable run/attempt ID, role, assignment snapshot, base SHA, source revision, project context/policy/profile digest, approved scope/test digest, budget and idempotent submission identity. |

Reuse policy_versions and existing run assignment snapshots wherever possible. Add tracked migrations only when the current schema cannot represent a required durable invariant. Test both fresh migration and upgrade, existing records and backwards compatibility. Do not silently reinterpret legacy assignments; unverified profiles are unavailable/handoff-only.

### 4.2 Small interfaces, not a new parallel workflow engine

The following are **illustrative signatures**, not claims about existing types or compulsory package paths. Adapt the names to existing internal/agent, internal/provider, internal/runner and runner/sandbox interfaces. Keep dependencies acyclic; reuse generation and execution results where they carry all required semantics.

~~~go
type RuntimeAdapter interface {
    Probe(ctx context.Context, profile RuntimeProfile) (Capabilities, error)
    Start(ctx context.Context, job BoundJob, sandbox SandboxRef) (SessionRef, error)
    Events(ctx context.Context, session SessionRef) (EventStream, error)
    RequestCancel(ctx context.Context, session SessionRef) error
}

type SandboxManager interface {
    Prepare(ctx context.Context, spec SandboxSpec) (SandboxRef, error)
    Inspect(ctx context.Context, ref SandboxRef) (ObservedSandbox, error)
    Stop(ctx context.Context, ref SandboxRef) (StopEvidence, error)
    Collect(ctx context.Context, ref SandboxRef, scope ExportScope) (CandidateEvidence, error)
    Destroy(ctx context.Context, ref SandboxRef) error
}
~~~

Use existing trusted journal and stable operation IDs for Prepare/Start. A failed or timed-out Start may have started a runtime; return an explicit ambiguous outcome and reconcile before another launch. Event readers must be bounded, cancellation-aware, drain stderr separately, handle malformed/truncated JSON, cap output and support backpressure; never wait indefinitely. Runtime adapters must not have direct access to database or publisher credentials.

**Required capability report:** protocol/version agreement, model acceptance, Text tool denial, effective tool catalog, Developer edit/command ability, filesystem confinement, client tool mediation versus runtime-local tools, external isolation support, noninteractive auth mode, endpoint restriction, cancellation semantics, stop proof, usage support and evidence timestamp. A reported capability is not a test result; record observed conformance for the full profile fingerprint. Unknown capability defaults to unsupported.

**Normalized event contract:** attempt ID, role, session ID, monotonically assigned event sequence, timestamp, event kind, bounded sanitized payload and optional vendor code. Minimum event kinds: started, text_delta, tool_requested, tool_allowed/denied, tool_started/finished, usage, warning, turn_finished, error, cancel_requested and stop_observed. Where a runtime cannot report tool events reliably, say so; do not synthesize fake execution telemetry. Stop evidence comes from the trusted backend, not from an adapter's final message. Human run status must distinguish turn completion from process termination.

## 5. Transport and provider strategy

### 5.1 ACP client

Implement the smallest ACP v1 client subset needed for conformance. Use a maintained Go implementation only after reviewing maintenance, license and protocol compatibility; otherwise use a narrowly scoped JSON-RPC implementation with bounded framing. Pin the protocol revision. For each attempt:

1. Launch the pinned agent/bridge with a clean, dedicated configuration and stdio/session boundary; reserve budget before launch.
2. Initialize and negotiate actual capabilities, including supported protocol version. Reject an incompatible or missing required capability. Do not treat optional capabilities as universally available.
3. Create a fresh session with only the sandbox workspace as cwd. Disable unapproved MCP servers, plugins, remote tools, hooks, discovery, auto-updaters, subagents and ambient config as applicable. No resuming untrusted prior user sessions.
4. Submit the approved prompt/context using the actual protocol and pinned adapter. Scope session IDs and callbacks to the attempt.
5. Consume session updates and map to typed events. Handle permission requests deterministically against immutable owner policy. Unknown/unapproved permission is denied; a vendor prompt must not automatically escalate the role.
6. Optional ACP client filesystem/terminal methods are supported only through an attempt-scoped implementation. Reject path traversal, symlinks/hardlinks escaping roots, wrong session IDs and unapproved commands/locations. If the client does not implement a capability, declare it absent. Runtime-local tools still require outer sandbox enforcement.
7. Request cancellation, stop the sandbox/process group on bounded timeout, confirm no descendants remain, reconcile and persist evidence before any retry. Protocol acknowledgement alone is insufficient.

Test with a deterministic fake ACP server before native binaries. A provider-specific bridge may use supplementary configuration when necessary. Do not claim ACP standardizes model selection, permission enforcement, token metrics or authentication across all vendors.

### 5.2 Provider compatibility matrix and initial targets

| Harness | Preferred transport to probe | Key issue to validate | Fallback implementation path (not automatic at runtime) |
| --- | --- | --- | --- |
| Codex | Community codex-acp bridge backed by App Server, pinned and audited | #120 nested Bubblewrap; externalSandbox support on exact server version; Text catalog must remain empty; clean stop | Pinned direct App Server adapter for controlled external isolation, or retain native CLI where compatible. |
| Claude Code | claude-agent-acp bridge using Claude Agent SDK, subject to allowed auth | Tool allow-list is not sandboxing; distinguish Bash sandbox from Read/Edit/Write; disable inherited tools and settings; supported noninteractive auth | Version-pinned native headless CLI using verified stream-json/config contract and permitted end-user auth, or API-key SDK connection. |
| Gemini / Antigravity | agy acp with documented session isolation if supported by pinned release | Linux namespace compatibility, tool denial, native headless auth, soft errors despite exit 0 | agy headless JSON adapter if it meets the same contract. Do not reuse the old Gemini CLI adapter blindly. |
| OpenCode | opencode acp | Distinguish harness and underlying model; pinned permission syntax, workspace/home discovery and server isolation | Pinned native JSON/CLI/server adapter private to one attempt. No shared persistent user server. |

The bridges are candidate integrations, not verified dependencies. Inventory exact installed/artifact versions and licenses before implementing. Confirm current official docs and actual negotiated behavior; do not invent flags or assume the latest version supports the pinned release. For unsupported contracts, record unavailable per role. Do not add all four runtime dependencies to the default application image at once; use targeted versioned runner images, cached/pinned artifacts, and a reproducible installation manifest.

### 5.3 Direct model API extension (deferred)

An OpenAI, Anthropic or Gemini API adapter can implement the same interface with an orchestrator-owned tool loop and sandbox-scoped executor; model tool calls are proposals, not executions. This may give tighter tool control than a coding CLI, but requires building context/tool-loop logic, structured outputs, retry handling and billing integration. Keep interface extensible; do not build this now or use API keys as an automatic substitute for a failed CLI connection. Different models have different capabilities and pricing.

## 6. Common Sandbox Manager

### 6.1 Docker backend (Local v1)

Make the existing RunnerManager and sandbox policy the source of truth. For every attempt, launch with a trusted immutable spec and stable journal ID; verify image digest and platform, mounts, network, security profile, resource constraints and terminations against observed engine state. The manager is the only component allowed to talk to Docker. Default appliance must remain handoff-only.

Minimum protections (preserve current protections or prove strictly equivalent):

- Linux ARM64, pinned image digest, non-root UID/GID (existing probe UID 10001), read-only root filesystem, drop all Linux capabilities, no-new-privileges, default/enforcing seccomp and applicable LSM protections. No privileged containers, host PID/network/IPC namespaces, broad capabilities, daemon/socket mounts or host home mounts.
- Per-attempt private temporary HOME/config, bounded writable scratch and workspace, non-shared cache only if explicitly safe. Inputs mounted read-only; no .git, host SSH agent, API keys, OAuth files, hidden app state or raw Docker credentials. Frozen acceptance files and approved context are immutable.
- Text receives only the minimum approved context, no writable project tree and no effective tools. Reviewer is read-only; when using Text role, it has no effective tools and sees bounded verified evidence. Test Author may produce proposed acceptance artifacts only in its separate bounded output area; never edit the approved bundle. Preserve existing project role rules; the first native gate is Text and Developer, additional role-specific privileges need separate conformance.
- Developer writes only to a private staging workspace. Enforce the approved writable scope with mount/permission policy where possible; all exported diffs must be validated independently against base and allowed/denied paths. Distinguish prevention from detection: if a protected path needs to be immutable, rejection after mutation is not enough. Never export an invalid workspace or accept a changed frozen input. Disallow device nodes, special files and path escapes; reject unexpected links and unsafe archives.
- Network none for offline probes and verifier. Live Developer connection requires a separately designed restricted model path: controlled endpoint, no unrestricted DNS/Internet, no host service access, no credential in readable environment/files, no generic proxy. Prove that tool subprocesses cannot steal credentials or use the channel beyond its scope/limits. If the chosen harness cannot satisfy this, do not enable it.
- Finite wall time, inactivity timeout, output bytes, file count/size, CPU, memory, PIDs, tmpfs/archive size, requests and tokens/budget where measurable. Use existing profile bounds rather than hard-coded production limits. Reuse durable quota reservations and count retries/resumes; unknown usage remains unknown, never zero.
- Manager stops the entire runtime tree (including shell, background children, bridge, subagents if any); inspect authoritative engine state; verify no surviving workload before extraction/release. Stop unknown → quarantine, retain reservation/lease, forbid retry/reassignment. Do not export or publish from a running or ambiguous sandbox.

Keep the verifier fresh and network-disabled. Developer tool output such as "tests passed" is not acceptance evidence.

### 6.2 Optional alternative backend

The contract should allow a MicroVM backend if a supported harness cannot meet the Docker constraints. Evaluate Docker Sandboxes or another documented local VM isolation backend only in a separate approved experiment. Dedicated kernel isolation may make nested sandbox behavior more compatible, but setup, mounts, networking, credentials, cancellation/reconciliation, licensing and host support must all be proven. Docker Sandboxes is not the same as Docker containers, and may require additional host setup. Do not mandate it or introduce an automatic Docker-to-MicroVM switch in Local v1.

## 7. Resolve #120 with a bounded experiment

This is the first provider-specific implementation work. Do not weaken Docker to make a green test.

### A. Reproduce and preserve

Use the existing script and pinned public artifact checksum. The current script expects a local codex-npm-linux-arm64-0.180.0.tgz and digest-pinned local ARM64 verifier image. Keep the original offline Text and Developer cases as controls.

~~~sh
# Run from repository root; paths and image ID come from trusted local fixtures.
CODEX_ARM64_ARCHIVE=/absolute/path/to/codex-npm-linux-arm64-0.180.0.tgz \
  GAO_VERIFIER_TEST_IMAGE=sha256:<local-verified-image-id> \
  GAO_CODEX_PROBE_CASE=text sh scripts/test-codex-native.sh

# Same variables, GAO_CODEX_PROBE_CASE=developer for the failing control.
~~~

Check exact kernel/Docker Desktop version, architecture, UID, image, observed security policy, stderr, exit status, namespace control and tool request/response. No host security changes. The original script has network none, read-only root, dropped capabilities, no-new-privileges, non-root, bounded tmpfs/resources and read-only fixtures; retain these. If diagnostics do not identify the denied rule, record unknown instead of asserting a root cause.

### B. Test externally enforced isolation through App Server

The pinned upstream Codex App Server protocol for rust-v0.180.0 defines a SandboxPolicy externalSandbox variant with networkAccess restricted/enabled, and TurnStartParams supports a sandboxPolicy override. ExternalSandbox represents a runtime already operating inside an external sandbox; it does not create or enforce that sandbox. The ThreadStart sandbox enum and CLI --sandbox flags are different. **Do not pass --sandbox externalSandbox to codex exec.** Verify exact server/bridge behavior and generated protocol schema before implementation.

- Within the unchanged outer Docker boundary, run an offline App Server experiment using the existing loopback synthetic Responses fixture, fresh config, no credentials, and the same pinned binary. Negotiate server protocol and inspect the effective policy. Use the supported per-turn externalSandbox variant with networkAccess restricted only if the actual pinned runtime accepts it. If the ACP bridge cannot express and verify the required policy, probe direct App Server under the common runtime interface rather than patching an unverified bridge or weakening security.
- Developer positive fixture: model receives the expected permitted tool(s); it requests only a known harmless edit to the staged credit.go. Assert the exact bytes, request count, event sequence, no other changed file, immutable inputs and verified termination. Add a realistic Go regression fixture through the existing independent verifier: frozen test fails on base for the intended assertion, passes on candidate with baseline checks.
- Negative tests: Text empty catalog and injected tool rejection; rejected out-of-scope write/candidate, immutable frozen test, no external network/host credential/daemon access, no inherited config, no child left after cancellation or deadline. Use controlled sentinel paths and isolated fixtures, not host secrets.
- Confirm the outer boundary is enforced even when the inner agent reports broad filesystem access. A model permission flag alone does not pass.
- If the runtime requires a weaker outer policy, the probe fails. Keep #120 open with the exact reason, and separately propose a compatible backend or runtime route. No privileged, SYS_ADMIN, seccomp=unconfined, blanket LSM disable, user-namespace host mutation, or broad workspace/credential mounting as a workaround.

### C. Integrate only after evidence

Add the passing path behind a pinned offline profile and the existing opt-in dispatch mechanism; add a repeatable probe and record whether ACP or App Server was used. Never silently change transport on an existing attempt. If the scope or task snapshot differs, obtain fresh approval. The existing combined failing probe is not to be silently skipped or marked green. If a supported alternative meets the Developer contract and the owner accepts the runtime configuration, document that it resolves the supported path rather than claiming nested Bubblewrap itself was fixed. #120 is complete only after the documented offline acceptance and owner review; L3 native acceptance remains separate.

## 8. Authentication, network, usage

Provider authentication is not standardized by ACP. Offer only a connection/auth combination supported by the pinned vendor runtime and applicable terms. Distinguish native CLI user sign-in, API key and cloud/ADC modes in the UI and connection metadata. Do not assume a ChatGPT/Claude/Google subscription grants API usage or interchangeable credentials.

- **Codex:** preserve the existing synthetic restricted model channel. Live sign-in/API-key handling, allowed endpoint and secret isolation require separate owner approval and actual evidence.
- **Claude:** review Anthropic's current legal/compliance guidance. Do not collect/copy subscriber OAuth credentials, offer Claude.ai login through a third-party integration, route subscriber requests on behalf of other users, or assume Agent SDK can reuse a subscription token. A permitted native unmodified CLI sign-in and an API-key/approved cloud SDK connection are different modes. Validate whether the product architecture and credential isolation meet terms before enabling.
- **Antigravity:** check agy native sign-in and supported API key/ADC modes for exact release, account and platform; don't transplant Gemini CLI credentials or assume SDK authentication equals CLI authentication.
- **OpenCode:** explicit harness + chosen underlying provider/model + allowed connection. Do not inherit other credential stores, use public defaults, or allow provider switching inside the harness.

The trusted connection broker owns secrets and strips authorization from logs. Prefer scoped credentials injected only into a narrow trusted egress component, not environment variables beside untrusted shell tools. Reject cross-project/run traffic, arbitrary upstream URLs, redirects and requests exceeding time/byte/count/budget limits. For a native auth scheme that cannot meet the security/terms contract, keep that profile unavailable. Any change to a paid connection, API mode, egress policy or credential handling requires explicit approval. A usage estimate is not an actual token count; record usage source, units and unknown values separately, settle once using existing durable reservations.

## 9. Run lifecycle, recovery and publication

The new interface is called inside established L3 workflow steps; it does not create new top-level workflow semantics.

1. Owner-approved Task and explicit Run start; capture project context, policy and role assignment snapshot. Preserve the existing technical approval gates. The V2 Ticket→multiple Tasks→explicit Run API correction is a separate workstream; this document does not authorize changing unrelated intake semantics.
2. Reserve budget and create durable dispatch intent with stable invocation ID and fenced lease. Validate profile availability and immutable bindings.
3. Manager prepares attempt environment; adapter initializes, verifies capabilities, starts session. Capture bounded events; reject wrong/missing binding or unsupported capabilities before execution.
4. Completion requires the expected role contract, trusted stop, validated result and durable evidence. A success exit code, agent text, protocol turn_finished or reported tool result alone is insufficient.
5. On error, rate limit, exhausted budget, deadline or ambiguous dispatch, request stop. Known stopped → persist status and usage → NEEDS_HUMAN; unknown stop → quarantine and keep reservation/lease. On worker restart, reconcile the same intent and manager journal; do not duplicate work.
6. Owner chooses retry/reassign/cancel through current recovery API only after confirmed stop. Reassign requires new immutable assignment and fresh approvals; retain prior attempt history and settle old usage once.
7. Trusted extraction compares candidate with base and scope, verifies frozen inputs; independent verifier runs exactly the approved acceptance bundle. Reject baseline failures that do not demonstrate intended regression. Read-only reviewer evaluates exact verified digest. Only separately approved candidate may be sent to trusted publisher, using existing reserved branch/draft intent and idempotent reconciliation. No auto-merge.

Error taxonomy to map to existing status codes (examples, not mandated new enum names): UNSUPPORTED_RUNTIME, CAPABILITY_MISMATCH, AUTH_REQUIRED, AUTH_MODE_UNSUPPORTED, SANDBOX_INCOMPATIBLE, MODEL_CHANNEL_DENIED, TOOL_DENIED, RATE_LIMITED, BUDGET_EXHAUSTED, PROVIDER_ERROR, TIMEOUT, PROTOCOL_ERROR, CANDIDATE_REJECTED, VERIFICATION_FAILED, STOP_UNCONFIRMED. Keep vendor diagnostic code and redacted actionable detail. Avoid claiming a specific blocker when evidence only says unknown.

## 10. Conformance suite (mandatory per runtime profile)

Implement a reusable test harness over adapter and sandbox contracts. A fake adapter proves orchestration behavior, not native compatibility. A synthetic native probe proves the pinned binary/bridge behavior, not live credentials or real model quality. Separate all three evidence levels.

| ID | Test | Required evidence |
| --- | --- | --- |
| C01 | Pin and preflight | Correct binary/bridge/image digest, Linux ARM64, role/model/connection/policy binding; mismatch fails closed. |
| C02 | Session isolation | Independent attempt IDs, fresh HOME, no previous session state or inherited config, no cross-run callback or output access. |
| C03 | Text | Empty effective model tool catalog and deliberate unsupported injected call; no command event, no mutation, valid terminal text. |
| C04 | Developer allowed edit | Expected tool request and exact scoped candidate bytes from synthetic input; no reliance on model self-report. |
| C05 | Protected inputs | Frozen test and read-only input mutation attempts cannot succeed; disallowed candidate paths, unsafe paths/links/archive entries rejected. |
| C06 | Isolation/network/credentials | Inspect restrictive launch spec; controlled synthetic canaries cannot access host/home/other run/daemon/DB/credentials or external routes; live model-channel test binds endpoint/role/model and finite limits. |
| C07 | Error/protocol | Malformed JSON, oversized output, lost/reordered responses, unsupported permissions, soft denial or false-success exit status → classified failure/denial; no invalid state transition. |
| C08 | Cancel/deadline | Cancel mid-turn, blocked stream and bounded child process; actual sandbox tree stops, not merely acknowledgement. |
| C09 | Unknown stop | Simulated lost manager response → quarantine, hold reservation, refuse new attempt, refuse extraction. |
| C10 | Crash/replay | Crash at intent-before-launch, launch-before-response, completion-before-settle; restart reconciles same ID, no duplicate launches or double settlement. |
| C11 | Budget/usage | Calls/time/budget cap enforced; no automatic retry/fallback; duplicate usage event doesn't double count; missing metrics labeled unknown. |
| C12 | Human recovery | Retry/reassign/cancel require correct owner, idempotency and confirmed stop; new assignment snapshot, approvals, preserved history. |
| C13 | Real verification | Approved frozen check fails on unchanged base for intended reason, passes exact candidate, unrelated baseline/checks pass; digest retained for review/publish. |
| C14 | Default configuration | Clean appliance remains handoff-only, no provider activation, network, credentials or Docker access from untrusted services; existing fixture path still passes. |

For Text/Reviewer apply role-specific no-write/zero-tool requirements; for Developer apply C04/C05/C13; for Test Author add scoped proposal and immutable approval tests. For each test record PASS/FAIL/NOT_RUN/UNSUPPORTED with reason, exact command, evidence path and profile fingerprint. Do not report provider as available on the basis of a mock pass.

### Evidence record (minimal example, not real data)

~~~json
{
  "profile_id": "codex-arm64-offline-probe",
  "provider_id": "openai",
  "model_id": "fixture-model",
  "runtime": "codex",
  "runtime_version": "0.180.0",
  "transport": "app-server",
  "adapter_version": "<pinned-version>",
  "image_digest": "<sha256>",
  "backend": "docker",
  "policy_digest": "<digest>",
  "role": "developer",
  "environment": "linux/arm64",
  "evidence_level": "native_offline",
  "checks": {"C04": "NOT_RUN", "C08": "NOT_RUN"},
  "activation": "disabled",
  "reason": "Illustration only; no results claimed"
}
~~~

Store bounded redacted evidence using the existing artifact/audit model and document exact reproducible commands. Pin the source revision, run/attempt and relevant digests. An image, binary, adapter, protocol, sandbox policy, connection/auth design or role change invalidates affected conformance until rechecked. A live activation record is opt-in and separate.

## 11. Implementation sequence and PR acceptance

Make small vertical slices. Reuse #120 for the existing Developer bug; add linked issues for separate architecture and provider work only following owner-authorized repository conventions. Each slice is a dedicated issue, branch, PR and evidence record. If issue creation is not authorized or blocked, stop before task changes per AGENTS.md. Update L3 Wiki and docs as slices land with permission. No automatic pushes or PR creation without authorization.

| Phase | Work | Exit gate |
| --- | --- | --- |
| R0: Design / inventory | Read current repo and L3 baseline; map existing interfaces, profiles, status, journal, limits and provider binaries; document ADR, profile fingerprint, policies and security boundaries. | Owner can review concrete proposed diff, no behavior/default changes. |
| R1: Shared runtime contract | Extend existing agent/runtime and sandbox contracts with capability and lifecycle evidence; adapt fake and existing offline Codex, preserve old fixture tests. Add fake ACP protocol and shared conformance harness. | Unit/race/DB replay and stop tests pass, no duplicate scheduler/manager, handoff-only unchanged. |
| R2: Codex #120 offline | Run existing controls, implement externally enforced sandbox experiment, native adapter path, exact scoped edit + frozen tests + stop evidence. | C01–C14 applicable offline checks pass on ARM64; unsupported remains explicit. Do not label live acceptance complete. |
| R3: Compatibility probes | Small Claude Code and agy ACP probes in same contract: versions, capabilities, isolated session, noninteractive/auth feasibility, tool denial, stop, synthetic edit where supported. Also inventory pinned OpenCode. | Record provider-specific gaps with no live calls; refine contract only for demonstrated cross-provider needs. No activation. |
| R4: Codex live acceptance | After separate approval: real approved connection, restricted live model path and bounded budget, native role acceptance, independent verification and restart/cancel. | Versioned Codex capability evidence, explicit opt-in activation, #9 L3 acceptance as defined by current roadmap. |
| R5: Remaining adapters | Claude → Antigravity → OpenCode integration and verification one at a time, using same suite. Correct auth and native lifecycle reviewed per provider. | Each verified or unavailable with reason per role. No silent fallback; owner decides if unavailable providers may be deferred from v1. |
| R6: Real issue → draft PR | Approved disposable real Go repository workflow; immutable acceptance, actual scoped candidate, verified tests, review, human publish approval, exact one draft PR. | Real evidence, no auto-merge, recorded restart and duplicate-publication behavior. |

R0–R3 use synthetic credentials only and network-disabled tests. Early compatibility probes are not license to start another provider after Codex fails an actual Run. If R2 cannot pass under Docker restrictions, document the blocker and propose an explicitly approved alternate backend; continue only independent offline work permitted by the owner. R4–R6 and real publication require separate explicit approvals. Preserve L3 slice 9–13 gates rather than marking earlier slices complete by counting PRs. Do not claim dates or delivery percentages for uncertain native integration.

### Suggested file placement (adapt to actual code, not mandatory new packages)

- internal/agent: minimal role assignment/runtime contract additions and normalized results.
- internal/provider/acp: protocol adapter, fake server tests, per-harness bindings only as needed.
- internal/provider/codex: retain offline/native probe; add pinned App Server/ACP bridge test.
- internal/provider/modelchannel: reuse existing offline channel; live broker is a later separately gated slice.
- internal/runner and internal/runner/sandbox: extend the existing manager-backed executor with profile binding, authoritative stop evidence and safe extraction; do not add a second supervisor.
- internal/store/postgres: reuse reservations, leases, approvals, run recovery; additive migration only for proven durable data needs.
- scripts/: deterministic reproducible opt-in native probe runner; keep downloaded artifacts pinned and verified.
- docs/: this specification, provider capability matrix, runbooks, evidence links; milestone plan remains in Wiki per AGENTS.md.

### Required checks for every implementation PR

~~~sh
# From repository root, using installed compatible Go toolchain:
gofmt -w <changed-go-files>
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
# Existing focused checks and documented opt-in Docker / PostgreSQL tests
# for affected packages. Use disposable agent_orchestrator_test_* schemas,
# never the application schema. Clean up on success and failure.
~~~

Keep regular CI deterministic and credential-free. Native ARM64 probes are opt-in with local pinned artifacts and exact reproducible commands. CI without Docker/runtime artifacts must not claim those probes ran. If changing UI/API, follow repository web checks: npm ci, npm run check, relevant Playwright tests and webassets build/test, using documented commands. Test clean startup, same-volume recreation, interrupted run recovery and safe default handoff-only. Do not silently skip or loosen acceptance checks.

## 12. UX and operations follow-up (L4, not R0–R2)

Expose verified provider/model/runtime for each project role in AI Providers. Use horizontal provider cards as previously approved; separate Models, Connection, Permissions and runtime/backend compatibility. Display per-role availability, effective capability and reason, pinned version, last verification and usage source/unknown. Setup is owner-driven. The user changes provider/model only through the existing human-controlled recovery action, not a "fallback" setting. Runs shows step, exact stop reason, confirmed/unknown stop, budget, evidence, and allowed recovery actions. Avoid exposing raw logs with credentials or inventing metrics; no provider calls from frontend. The user should not need to install Go, Node, Git, PostgreSQL or all agent CLIs on macOS; only Docker Desktop plus explicit supported provider authorization. Optional backend prerequisites must be labeled.

## 13. Codex kickoff prompt (copy into Codex with this file)

~~~text
Read docs/multi-provider-agent-runtime.md and AGENTS.md, then inspect the
current branch, main, L3 Wiki/plan, issue #120, PRs #117/#119/#121, existing
agent/provider/runner interfaces and tests. The owner approved the
ACP-preferred + Common Sandbox architecture, not unrestricted execution.

Start with R0 and the smallest R1 implementation slice. Propose a concrete
file/interface map, describe existing pieces you will reuse, list exact
acceptance tests, and identify any incompatibility with current guarantees.
Follow the repository issue and branch rules; request authorization when
an external write or other separately gated action is needed. Do not
create a parallel scheduler, RunnerManager, approval store or provider
fallback. Preserve handoff-only default and existing fixture contracts.

Once the first slice is approved, make only the scoped changes. Use a fake
ACP server and deterministic conformance tests first. Then propose the R2
#120 offline experiment: reproduce pinned Codex 0.180.0 Text/Developer
controls, verify the actual App Server externalSandbox schema and test
its supported use under the unchanged outer Linux ARM64 Docker policy.
Never add privileged mode, SYS_ADMIN, unconfined security profiles,
host credential mounts or broad networking to get a passing probe.
If unavailable, record the precise evidence and keep the blocker open.
Do not claim a live model or provider is verified from synthetic tests.

Run required Go tests, race, vet, relevant Docker and disposable PostgreSQL
checks. Report commands, exact results, the files changed, profile and
image fingerprints, what remains unverified, and the next small slice.
Keep native activation disabled; no live model calls, paid usage,
credentials, provider switching, publication, pushes or deployment
without separate explicit authorization. Provide a short Vietnamese
summary for the owner. Do not proceed to later phases without direction.
~~~

## 14. Reference sources for implementation

Use pinned release documentation and actual probes rather than assuming latest CLI flags or protocol shapes.

- [Repository L3 plan](https://github.com/vucongthanh92/go-agent-orchestrator/blob/main/docs/l3-real-repository-workflow.md)
- [ACP protocol v1 overview](https://agentclientprotocol.com/protocol/v1/overview) and [initialization and capabilities](https://agentclientprotocol.com/protocol/v1/initialization)
- [codex-acp](https://github.com/agentclientprotocol/codex-acp); pinned upstream [SandboxPolicy.ts](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/app-server-protocol/schema/typescript/v2/SandboxPolicy.ts) and [TurnStartParams.ts](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/app-server-protocol/schema/typescript/v2/TurnStartParams.ts)
- [Claude agent ACP](https://github.com/agentclientprotocol/claude-agent-acp), [Claude Code sandbox](https://code.claude.com/docs/en/sandboxing), [headless](https://code.claude.com/docs/en/headless), [legal and compliance](https://code.claude.com/docs/en/legal-and-compliance)
- [Antigravity ACP](https://antigravity.google/docs/ide/extensions/acp/), [headless](https://antigravity.google/docs/cli/headless/), [sandbox](https://antigravity.google/docs/sandbox/), [SDK authentication](https://antigravity.google/docs/sdk/authentication/)
- [OpenCode ACP](https://opencode.ai/docs/cli/acp/), [permissions](https://opencode.ai/docs/permissions/), [CLI](https://opencode.ai/docs/cli/)
- [Docker seccomp](https://docs.docker.com/engine/security/seccomp/), [Docker Sandboxes agents](https://docs.docker.com/sandboxes-cli/agents/), [isolation](https://docs.docker.com/sandboxes/security/isolation/)
- Future API route: [OpenAI function calling](https://developers.openai.com/api/docs/guides/function-calling), [Anthropic tool use](https://platform.claude.com/docs/en/agents-and-tools/tool-use/how-tool-use-works), [Gemini function calling](https://ai.google.dev/gemini-api/docs/function-calling)

**Definition of success:** one reusable runtime contract, one authoritative sandbox lifecycle, multiple independently verified provider profiles, and evidence-backed human-controlled runs. A provider's internal sandbox implementation may differ; the required security and workflow guarantees do not.


## R2 evidence: Codex App Server (#120)

Run on 2027-01-01 with Docker Engine 29.10.2 (Docker Desktop, Linux ARM64), Codex 0.180.0 and
the unchanged container policy: no network, read-only root, UID 10001, no
capabilities, `no-new-privileges` and the default seccomp profile. The model is
synthetic. No account or credential was used.

| ID | Result | Evidence |
| --- | --- | --- |
| C01 | PASS | Unpinned image, missing version, unproven capability and wrong role stop before launch. The bridge checks the Codex version. |
| C02 | PASS | Two attempts have different sessions and containers. |
| C03 | PASS | Empty tool catalog, injected shell call refused, no tool event. Checked through App Server and `codex exec`. |
| C04 | PASS | One reported edit with the exact bytes. Developer catalog is `exec_command` and `write_stdin`. |
| C05 | PASS | Extra file, changed `go.mod` and a symbolic link are rejected. `/base` cannot be written. |
| C06 | PASS | An agent tool call cannot reach the network, Docker socket, host paths, credentials or the read-only root. |
| C07 | PASS, one case NOT_RUN | A tool that forges or floods bridge output fails the attempt; a provider error is classified. Truncated output is covered by the fake harness only. |
| C08 | PASS | Cancel during a model request and a deadline with a detached child both end with the container removed. |
| C09 | NOT_RUN natively | Needs a lost Docker response. Covered by the sandbox manager and fake harness tests. |
| C10 | PASS | Duplicate submission is refused. After a manager crash the orphan is removed and not replayed. |
| C11 | PASS for dispatch units | Budget denial and single settlement in `TestApplianceBudgetDispatch`. Synthetic token usage is reported but not stored. |
| C12 | PASS | `TestOwnerRunRecovery`. |
| C13 | PASS | Frozen test fails on base and passes on the candidate for several files and after one repair. A wrong fix is rejected. |
| C14 | PASS | Default fixture dispatch is unchanged and the appliance stays handoff-only. |

Starting App Server with the CLI probe's Text switches still offered
`multi_agent_v1` and `list_agent_models`. The adapter sets
`agents.enabled = false` for every role and also disables memories, hooks,
plugins and apps.

Not covered: live models and accounts, credential isolation, a real repository
and the installed appliance. The CLI Developer control still fails at
Bubblewrap, and the rule that denies the namespace is unknown.

## R3 evidence: Claude ACP handshake (#129)

The pinned `@agentclientprotocol/claude-agent-acp@0.120.1` bridge completed
`initialize` with ACP v1 on Docker ARM64 and exited with code 0 on stdin EOF.
The probe uses a read-only root, a fresh scratch HOME, an explicit empty
client capability set, and `--network none`. It does not start a session,
authenticate, send a prompt, or expose a tool callback.

The bridge declared session resume, MCP and several other capabilities. It
returned no authentication method IDs in this initialization response.
These observations establish the handshake and bridge shutdown only. They
leave the effective tool catalog, native session stop/recovery, auth
compatibility, and Developer isolation unverified.

```sh
fixture_dir="$(mktemp -d)"
chmod 755 "$fixture_dir"
npm install --prefix "$fixture_dir" --ignore-scripts --save-exact \
  @agentclientprotocol/claude-agent-acp@0.120.1
GAO_CLAUDE_ACP_FIXTURE_DIR="$fixture_dir" \
GAO_CLAUDE_ACP_NODE_IMAGE="$(docker image inspect node:26.5.0-bookworm --format '{{.Id}}')" \
  sh scripts/probe-claude-acp.sh
```

Observed Node image ID
`sha256:219fc9da91e7f29a9f32290ff598cdf8886fd68f421ff515c8f93434da39a271`.
Package preparation can reach the public npm registry. The actual probe
runs without networking or credentials. Appliance remains handoff-only.

## R3 evidence: Antigravity ACP handshake (#132)

Antigravity `agy` 1.6.7 negotiated ACP v1 over stdio in a Linux ARM64 Docker
container. Closing stdin after the initialize response produced exit code 0.
The probe used a fresh scratch HOME, read-only root, non-root UID, dropped
capabilities and `--network none`. It sent only `initialize`, declaring no
client tools. The response advertised session operations and three auth method
IDs: `oauth-personal`, `gemini-api-key` and `agent-platform`. The probe did
not invoke any of them. Session creation, actual tool behavior and interrupted
session recovery still require separate verification.

The public ARM64 archive came from the official installer manifest and the
probe verifies the pinned SHA-512 before executing the binary. No host install
is required. Prepare the archive separately, then run:

```sh
GAO_AGY_ARM64_ARCHIVE=/path/to/cli_linux_arm64.tar.gz \
GAO_ACP_NODE_IMAGE="$(docker image inspect node:26.5.0-bookworm --format '{{.Id}}')" \
  sh scripts/probe-antigravity-acp.sh
```

Observed Node image ID
`sha256:219fc9da91e7f29a9f32290ff598cdf8886fd68f421ff515c8f93434da39a271`.
The probe does not change appliance configuration or provider selection.
Handoff-only remains the default.

- [Google Antigravity ACP documentation](https://antigravity.google/docs/ide/extensions/acp/)
- [Official Linux ARM64 release manifest](https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/linux_arm64.json)
