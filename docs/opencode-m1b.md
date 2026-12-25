# OpenCode process adapter

The worker bridge is `runner.OpenCodeStep.Execute`. It maps an interrupted
runtime to the worker's stop-confirmation result only after the process adapter
reports that the process group has stopped. Normal output is handed back for
human handling until the role and verification workflow is connected.

For the PostgreSQL/process integration test, apply migrations 000001 through
000004 and load `migrations/tests/run_leases_seed.sql` in a fresh
`m2_runtime_check_*` schema. Set `RUNTIME_TEST_DATABASE_URL` to that schema
and run `go test -race ./internal/runner -run TestWorkerOpenCodeCancellation -count=1`.
This starts a controlled executable with the OpenCode event contract, requests
cancellation after its start event, and checks the final database state and
absence of the child's delayed write.

For live verification, additionally set `RUNTIME_TEST_OPENCODE_BINARY` to
the absolute installed CLI path and `RUNTIME_TEST_MODEL` to an approved
model. The test uses a temporary workspace with tools denied, then requests
persisted cancellation on the first start event. Live verification passed
on macOS with OpenCode 2.5.1, Codex at low effort, PostgreSQL 16.13 and the
Go race detector.

The Go adapter targets OpenCode 2.5.1 on macOS and Linux. It launches one
standalone CLI session in a caller-provisioned workspace with an explicit
environment. It takes an explicit model reference and passes the prompt as
one argument.

The adapter reads bounded newline-delimited JSON, binds events to one
session ID, and surfaces provider error types. A zero exit alone is
insufficient for success. The stream must include a terminal step with
reason `stop`. The independent verification gate remains responsible for
accepting a code change.

Cancellation sends SIGKILL to the process group, reaps the CLI, and checks
that the group no longer exists. A caller receiving `ErrStopUnconfirmed`
must quarantine the workspace. Use an OS isolation boundary for untrusted
work. A process group cannot contain descendants that leave the group, and
the signal does not confirm remote provider cancellation or billing.

Mock process and event tests run in the default Go suite. To opt in to a
live, text-only cancellation check using a configured Codex model:

```sh
OPENCODE_TEST_BINARY="$(command -v opencode)" \
OPENCODE_TEST_MODEL='openai/gpt-5.6-luna#low' \
go test ./internal/provider/opencode -run '^TestLiveCancellation$' -count=1 -v
```

The live test uses a temporary workspace, requests a synthetic marker
with tools denied, and cancels on the first `step_start` event. It requires
an existing OpenCode sign-in and may consume provider quota.
