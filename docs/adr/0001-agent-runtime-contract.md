# ADR 0001: Shared agent runtime contract

**Status:** proposed for owner review (#134).
**Applies to:** R1 and R2 of the [runtime plan](../multi-provider-agent-runtime.md).
**Baseline:** main `b55c5b8` (PR #133).

## Context

The offline App Server probe in #120 showed that Codex can edit files inside the
existing Docker boundary without Bubblewrap. The code that does it is not an
adapter yet:

- `internal/provider/codex/appliance_offline.go` runs a compiled Go test
  (`native.test`) inside the container.
- The same function accepts only the exact bytes of the known fixture answer, so
  a different correct edit would be rejected before verification.
- There is no shared definition of events, capabilities or stop evidence, so a
  second provider would need its own rules.

## Decision

### One contract over the existing RunnerManager

`sandbox.Manager` stays the only component that talks to Docker. It already
creates, inspects, stops, exports and journals one container per job. The
contract wraps its `Run` call. The `RuntimeAdapter` and `SandboxManager`
interfaces in section 4.2 of the plan are illustrative; splitting `Run` into
separate prepare, start and collect calls would create new ambiguous states and
bring no benefit to a one-shot attempt.

| Plan concept | Implementation |
| --- | --- |
| Runtime profile, capabilities, events, error codes | New `internal/agentruntime` |
| Sandbox lifecycle, stop proof, journal, reconcile | Existing `internal/runner/sandbox` |
| Host side of one attempt | New `runner.RuntimeRunner` over `runner.SandboxExecutor` |
| Developer in the candidate workflow | Existing `acceptance.Developer` |
| Scope, frozen files, verification, review | Existing `acceptance.Service.RunCandidate` |
| Leases, budget, recovery | Existing `internal/store/postgres` |

### The protocol client runs inside the container

`sandbox.Job` has no stdin, and giving a host process a live channel into an
untrusted container would widen the boundary. A small `agent-bridge` binary in
the runtime image starts the agent, speaks its protocol over stdio and writes
normalized JSON lines to stdout.

Everything the container writes is untrusted. A tool process runs as the same
user as the bridge and could forge lines, so:

- the host assigns attempt ID, role, sequence and time;
- the workload cannot report a stop, only the sandbox manager can;
- a `turn_finished` line grants nothing. The candidate still passes the scope
  check and the independent verifier.

### Profile fingerprint

A profile names the runtime, versions, transport, image digest, backend, sandbox
policy digest, role, model and observed capabilities. Its fingerprint is the
SHA-256 of those fields. Any change gives a new fingerprint and invalidates
earlier conformance results. A capability that has not been observed counts as
unsupported, and a missing required capability stops the attempt before launch.

### App Server first, `codex-acp` later

The plan prefers the `codex-acp` bridge and allows direct App Server when the
bridge is unproven. #123 set the direct App Server probe as the first
experiment, and it passed. #120 therefore uses App Server:

- it exposes the per-turn `externalSandbox` policy that the Developer needs;
- it adds no third-party bridge to audit.

`codex-acp` has not been probed. This is a sequencing choice, not a finding
against it. The transport is part of the fingerprint and never changes for a
running attempt.

### Inputs are protected in two ways

Approved originals live on the host and in a root-owned read-only `/base` copy,
so the agent cannot alter them. The `/workspace` copy is writable by design.
A changed input there is rejected on export. Frozen acceptance tests are not
given to the Developer as authority; the verifier uses the host copy.

## Conformance baseline for Codex offline

Status on the baseline commit, before R1 and R2.

| ID | Status | Evidence or gap |
| --- | --- | --- |
| C01 Pin and preflight | Partial | Archive checksum, image digest and CLI version are checked. No profile fingerprint. |
| C02 Session isolation | Partial | Fresh HOME and container per job. Cross-attempt events are not checked. |
| C03 Text | Pass through `codex exec` | `TestNativeCodexARM64/text`. Not tested through App Server. |
| C04 Developer edit | Pass for one fixture | `TestManagedAppServer`. Only one file and one accepted answer. |
| C05 Protected inputs | Partial | An extra file is rejected. Changing an input file or `/base` is not tested. |
| C06 Isolation canaries | Partial | Launch policy is inspected. No canary runs from an agent tool call. |
| C07 Protocol errors | Gap | The test client stops on bad frames; nothing maps them to a classified result. |
| C08 Cancel and deadline | Partial | Cancel during a model request passes. Deadline and a background child are not tested. |
| C09 Unknown stop | Pass | `TestAmbiguousLifecycleQuarantinesAndReconciles`. |
| C10 Crash and replay | Partial | Crash during a request and before settlement pass. |
| C11 Budget and usage | Partial | Dispatch budget passes. Runtime usage is not reported. |
| C12 Human recovery | Pass | `TestOwnerRunRecovery`. |
| C13 Real verification | Pass for one fixture | Frozen check fails on base and passes on the candidate. |
| C14 Default configuration | Pass | The appliance starts handoff-only. |

## Closing #120

- The CLI Developer control keeps running and keeps failing. The rule that
  denies the Bubblewrap namespace is unknown, and this ADR does not claim a fix.
- #120 closes when the applicable checks pass through the real adapter and the
  owner accepts App Server as the supported Developer route.
- Live model calls, credentials and activation remain R4 and need separate
  approval.

## Consequences

- Each provider needs a bridge mode that emits the shared events.
- Runtime images contain the bridge, so a bridge change needs a new image digest.
- Offline images also contain a synthetic model server. It must never be part of
  a live image.
