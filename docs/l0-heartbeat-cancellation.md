# L0: heartbeat probe cancellation — issue #57

## Scope and baseline

The owner closed quota-tail #42 as a triage decision after the original failure
was not reproduced. That is not a verified quota production fix. #45 remains
unresolved. This next L0-only slice starts from main `77c0d2b` (merged PR #56,
PR/main CI successful) on `issue/57/l0-heartbeat-cancellation`.

The historical PostgreSQL CI failure and a recent assigned-flow attempt both
reported a connection error containing `SASL auth: context canceled`, at different
workflow stages. The error text alone does not diagnose invalid credentials.
A deterministic worker test now establishes one concrete cancellation race that
can surface through a database probe, without any PostgreSQL/model dependency.

## Reproducer and fix

`RunOnce` starts heartbeat polling while its synchronous step executes. Once the
step returns, it cancels the heartbeat context and waits for the heartbeat loop.
If the loop is in `CancellationRequested`, the canceled RPC may return a wrapped
`context.Canceled`. The old loop propagated that error, so `RunOnce` returned
without persisting the completed step. Its subsequent `Renew` branch already
handled this same deliberate heartbeat-shutdown cancellation.

The three-line fix applies the existing check to the cancellation probe branch:
only a canceled heartbeat context together with an error matching
`context.Canceled` is treated as normal shutdown. The step result, fresh final
cancellation check, current fence and `Finish` gate still decide the transition.
This does not independently confirm any runtime has stopped.

Tests coordinate entry into the probe before allowing the step to finish; no
sleep assumes a race occurred. They fail on the unchanged baseline because
`Finish` is never called. Table cases also prove real database errors, deadlines,
unrelated cancellation and durable user cancellation remain errors. No existing
assertion, deadline, stop/quarantine, quota or publisher rule is weakened.

This establishes a worker bug and its fix, not proof that every historical
PostgreSQL failure has the same cause. Keep historical symptom uncertainty
visible until repeated integration checks and actual CI establish acceptance.

## Verification

Results are appended after commands complete. This slice uses synthetic offline
providers, temporary test schemas and a separate temporary PG19 container. The
owner's application database, migration17, credentials and services are untouched.
No Web files or provider implementations change; #42 investigation evidence
remains uncommitted in the original worktree. The owner subsequently authorized commit, branch push and a PR for this slice;
merge remains a human decision.

### Observed integration evidence

- New offline regression tests fail against unchanged main `77c0d2b`: normal
  and wrapped probe shutdown return errors, and completed-step `Finish` is not
  called. Negative cases for real errors/deadlines/durable cancellation pass.
- `go test -race ./internal/worker -count=30`: candidate passes all repetitions.
- Three sequential `TEST_CASE=assigned` matrices on PG19 pass all nine scenarios,
  with Docker executing frozen tests and GitHub mocked. No original assertion or
  deadline changed. No native provider environment was supplied.
- The full `sh scripts/test-postgres.sh` matrix passes on PG19, including the
  historical changed-PR-head path, cancellation, lease/fence recovery, unknown
  termination/quota retention, approvals, memberships, mocked publication and
  workspace lifecycle. This is evidence for this candidate, not a claim that
  the historical quota-tail cause or every database failure is established.
- `go vet ./...` passes; formatting and `git diff --check` pass.

Go uses version 1.27.5, `GOMODCACHE=/private/tmp/go-agent-mod` and
`GOCACHE=/private/tmp/go-agent-build-cache`. PG19 is a temporary `postgres:19.0`
container `gao57-postgres19`, tmpfs storage, loopback port 55443; host test URL
`postgresql://dev:dev@127.0.0.1:55443/dev_db?sslmode=disable`, inside-container
URL using 5432. The cached offline Docker verifier is
`sha256:ca1f1d34f42312105bad1169961bd416ca5b6b165ebc3fb5fdd62e026853bf46`.
All integration schemas use generated `agent_orchestrator_test_*` names.
Cleanup audits found zero remaining test schemas on PG19 and the owner's PG16;
PG19 was removed and no test runner containers remained. Owner services stayed
running. No application migration or data/config modification was performed.

Final `go test ./... -count=1` and `go test -race ./... -count=1` both passed,
run sequentially after the PostgreSQL matrix. No frontend changes were made;
Web/browser checks were not rerun for this worker-only slice. There is no
candidate CI result claimed by these local checks. Pre-publication review repeated
worker race count=30 and vet successfully. Publication is separately owner-authorized.
