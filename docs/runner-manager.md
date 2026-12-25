# Isolated RunnerManager (issue #30)

`internal/runner/sandbox` provides the local Docker lifecycle boundary. It
executes only an explicit argument vector in a trusted, locally available image
pinned by digest. It never pulls images automatically or chooses provider/model
endpoints. The current profile is offline (`network=none`), with no provider,
DB, GitHub credential or Docker socket passed into the workload.

## Enforcement and lifecycle

- Dedicated container and tmpfs workspace per attempt; no host bind mounts or
  image-declared volumes. Root filesystem is read-only. A separate root-owned
  base is made read-only to the unprivileged workload before execution.
- UID/GID 10001, all capabilities dropped, no-new-privileges, Docker builtin
  seccomp, private IPC/cgroup namespace, no published network ports or routes.
- Default 1 CPU, 256 MiB memory/no swap, 32 PIDs, 32 MiB workspace, 32 MiB base,
  8 MiB scratch, 1 MiB shared memory, one-minute total deadline. Configuration
  has finite bounds; startup rejects unsupported/unconfirmed isolation.
- Inspect Docker policy and verify actual cgroup-v2 CPU/memory/swap/PID values
  before executing untrusted argv. Read-only trusted images must supply the
  basic `/bin` tools used for provisioning/export.
- Bound input size/files, command output and exported archive. Reject escaping
  paths, duplicate entries, links/devices/FIFOs and sensitive credential paths.
  This is path policy, not an assertion that arbitrary file contents contain
  no secrets: the trusted checkout must select only approved input material.
- Capture an immutable candidate archive using tar inside the live tmpfs.
  Stop the complete container, including detached/setsid descendants, and
  require `Running=false` and PID 0 before returning any candidate data.
  Frozen-check/scope verification must run on the captured snapshot; an export
  alone is not a verified candidate or a workflow approval.
- Persist an ownership nonce and deterministic resource name before create.
  Journal writes are synced; OS lifecycle locks prevent concurrent recovery.
  Never submit the same job ID again, even after successful cleanup. Reconcile
  an ambiguous operation; an explicitly authorized new attempt needs a new ID.
- Claim the attempt ID atomically before validation/preflight. Existing IDs
  always require reconciliation, even with a cancelled context, malformed
  input or unavailable engine; those errors cannot confirm an older runtime's
  termination. A durable RESERVED journal records that no create was submitted;
  PROVISIONING is synced before the engine create command.
- On unconfirmed stop, retain journal/resource references, discard exported
  candidate data and report `TERMINATION_UNCONFIRMED`. PostgreSQL worker
  quarantine immediately sets NEEDS_HUMAN, increments the fence, and retains
  the project/user slot and quota reservation, even if cancel was requested.

The `runner.SandboxStep` bridge binds job IDs to run/fence and never returns
READY_FOR_PR. Successful execution still awaits independent workflow checks.
The existing OpenCode process bridge now also reports unknown stop through the
same worker quarantine path. `cmd/worker` remains fixture/handoff-only until the
separate real-workflow integration is implemented.

## Synthetic entry point

For the fixture image used in local verification, explicitly fetch its pinned
digest first. Image retrieval is a trusted setup operation, outside the runner:

```sh
docker pull busybox@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028
go run ./cmd/runner-demo \
  --image busybox@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028 \
  --state-dir /private/tmp/go-agent-runner-journal --scenario success
```

Use `--scenario cancel` for the synthetic child-process cancellation fixture.
Expected success/cancel return 0 only after confirmed stop. Unknown teardown or
any unexpected failure returns 1; invalid configuration returns 2 in the compiled
binary. Record the job ID printed at startup. After a manager crash, run with
`--reconcile --job-id <existing-id>` and the same state directory to stop/remove
only the owned workload; reconciliation never executes code again. Ownership
mismatch or unavailable engine is a human intervention case. Keep the private
journal directory persistent in the future appliance's data volume.

## Checks and boundaries

Default Go tests use no Docker, internet, DB or models. Opt-in Docker checks:

```sh
SANDBOX_TEST_IMAGE=busybox@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028 \
  go test -race ./internal/runner/sandbox -run '^TestDockerIsolationAndCancellation$' -count=1 -v
```

The fixture checks unprivileged execution, inherited-credential absence,
read-only base/root, no route/socket/DB mount, bounded tmpfs storage, cancellation
of ordinary and setsid children, the real wall-clock timeout, link rejection,
container removal and immutable candidate capture.
The fixture also injects a lost inspection response while a real container
remains running, verifies that its candidate is withheld and journal quarantined,
then reconciles/removes that owned container without re-executing the job.
It separately exercises an actual unbounded stdout producer to enforce the
output limit. Unit tests cover archive
boundaries, stream limit/callback bypass, lifecycle locking, ambiguous engine
responses, persisted quarantine and recovery without resubmission.
The PostgreSQL suite adds `TestWorkerQuarantinesUnknownTermination`; its test
schema follows the established auto-cleanup convention.

Current platform: Go on macOS/Linux controlling a Linux Docker daemon with
cgroup v2 and builtin seccomp. This was locally exercised with Docker Desktop;
it is not a security certification or a VM-equivalent hostile-code boundary.
Trust the daemon and curated image. The manager has powerful Docker authority;
only the control plane receives it. An unavailable engine cannot prove stop.
If resource deletion has an ambiguous response, preserve the journal and
inspect the resource rather than blindly re-executing. SIGKILL can interrupt
the manager; startup reconciliation/operator handling is required.

Real OpenCode coding is a later integration. Its safe provider connectivity,
role-specific sessions, minimal supported model settings and usage reporting
must be verified before enabling live jobs. Do not bypass network isolation by
copying the host's HOME/auth directory into this runner.

## Local verification evidence

- `go test ./... -count=1`, `go test -race ./... -count=1` and `go vet ./...`
  passed with Go 1.27.5 on the development machine.
- Seven Docker scenarios passed under race detection on Docker 29.10.2 with
  the pinned BusyBox fixture: isolation, cancel, timeout, storage exhaustion,
  symlink, uncertain inspection/reconciliation and output exhaustion.
- All thirteen PostgreSQL integration cases passed on the owner's PostgreSQL
  16.13, including immediate quarantine while cancellation is pending and
  preservation of reserved quota. The normal suite uses auto-cleaned schemas.
- `cmd/runner-demo` success and cancel both returned confirmed stopped results
  and exit 0. Inspection afterward found no owned runner containers and no
  test schemas; application migration count remained eleven.
- CI configuration now includes the Docker scenarios, but no CI result for
  this branch is claimed before an owner-authorized push/PR.
- Pre-publication review found a duplicate-ID/preflight false-stop regression.
  The same four-case regression test failed on the original candidate and
  passed after the identity reservation fix, without changing the test.
