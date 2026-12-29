# L0 quota-tail investigation — issue #42

## Baseline and scope

Main `77c0d2b` contains merged PR #56. Both PR jobs and main CI run
52291382559 succeeded. Issues #55 and #35 were updated with that evidence.
This investigation uses branch `issue/42/l0-quota-tail` and reuses existing #42.
No provider, quota policy, migration, runtime or workflow assertion is changed.
No live model, publisher, application database operation or later-phase work is
part of this slice. Unknown-stop quarantine and reserved slots remain mandatory.

## Observations

Three sequential attempts ran the existing `TEST_CASE=assigned` matrix on
PostgreSQL 19 with the cached offline Docker verifier. Attempts one and two
passed all three scenarios (full flow, swapped assignments, changed assignment).
Attempt three failed in `TestDurableAssignedFullFlow` at test-author dispatch:
`found=true`, PostgreSQL connection `failed SASL auth: context canceled`.
Its planner/test-author/verification operations were STOPPED. It did not reach
the quota tail. This reproduces the historical database-error symptom at a
different dispatch stage, not an authentication diagnosis or a quota-tail fix.
No credentials or deadlines were changed to obtain the passing attempts.

The original #42 failure was not reproduced by these full flows. A dedicated
controlled experiment does reproduce its externally visible combination:
`RunOnce` returns `found=false, err=nil` while exhausted work remains QUEUED.
That combination is legal when selection could not examine the run.

| Controlled condition | First claim | After lock release |
| --- | --- | --- |
| No contention, exhausted account | NEEDS_HUMAN / QUOTA_OR_MEMBERSHIP_BLOCKED | Stable; no repeated rejection audit |
| Project row held FOR UPDATE | No work; QUEUED, unchanged fence/version, no audit | NEEDS_HUMAN on next claim |
| Run row held FOR UPDATE | Same | Same |
| Repository advisory transaction lock held | Same | Same |
| Owner advisory transaction lock held | Same | Same |

The fixture explicitly holds a separate transaction, performs the worker claim,
then releases it. No sleeps infer lock ownership. Assertions also require zero
reservations/usage, no retained worker/lease, one rejection audit and idempotent
subsequent polls. The original full-flow assertion remains byte-for-byte intact;
there is no added retry around it, removed test, expanded deadline or forced
state update to make it pass.

`claim_run` uses SKIP LOCKED and pg_try_advisory_xact_lock. It can return no row
before `Team.Reserve` is called. A generic no-work poll therefore does not prove
that a particular queued run failed its quota check. This establishes a possible
path, not proof that one of these locks caused the original intermittent #42.
Advisory keys are database-wide; separate test schemas alone do not isolate the
repo/owner key namespace. Whether another client held such a lock during the
historical failure is unknown. The serialized quota-worker global lock does not
cover every raw claim or independent advisory-lock holder.

## Changes for review

- `TestQuotaTailContention` adds an opt-in deterministic matrix under the existing
  dispatch test-schema guard. It changes no production behavior.
- `TEST_CASE=quota-tail` runs only this matrix; the full PostgreSQL script also
  includes it. Existing test cases/assertions remain enabled.
- Existing quota-tail failure diagnostics now include eligibility timestamps,
  fence/version, cancellation, quota accounts and aggregate advisory-lock counts.
  These contain synthetic fixture data only, no process arguments or secrets.
  They are post-failure observations, not a snapshot of the earlier claim;
  do not infer a root cause from absence of a lock afterward.

## Verification and next decision

Results are recorded after verification completes. Keep #42 open. No production
fix is claimed; a future failure must distinguish no eligible run, lock/slot
contention and an actual reserve rejection. Investigate the PostgreSQL context
failure in a separate scoped L0 slice; #45 is also unresolved. L0 is not complete.

### Check evidence

Go 1.27.5 on macOS ARM64, with `GOMODCACHE=/private/tmp/go-agent-mod` and
`GOCACHE=/private/tmp/go-agent-build-cache`:

- `go test ./... -count=1`: pass.
- `go test -race ./... -count=1`: pass.
- `go vet ./...`: pass; repeated after final test cleanup.
- `go test -race ./internal/store/postgres ./internal/httpapi -count=1`: pass
  after the final uncontended-first-claim assertion was added. Opt-in database
  cases are exercised separately below rather than by these default commands.
- `TEST_CASE=quota-tail ... sh scripts/test-postgres.sh`: all five subcases pass
  in five fresh PostgreSQL 19 schemas and two fresh PostgreSQL 16 schemas. Earlier
  repetitions preceded the additional immediate uncontended-state assertion;
  the final version passed on each version.
- `TEST_CASE=assigned ... sh scripts/test-postgres.sh`: attempts one/two pass
  all three scenarios; attempt three fails at the earlier database connection
  context cancellation described above. This command is **not fully green**.
- `sh -n scripts/test-postgres.sh` and `git diff --check`: pass.
- No Web files changed; Web/browser checks were not rerun for this investigation.
  Main merge CI was verified separately, not presented as candidate CI.

PG19 used a temporary `postgres:19.0` container `gao42-postgres19` on loopback
55442 with tmpfs storage. The host test URL was
`postgresql://dev:dev@127.0.0.1:55442/dev_db?sslmode=disable`; the explicit
`TEST_PG_DATABASE_URL` inside the container used port 5432. PG16 used the owner's
`postgres-db` and the same synthetic test account on loopback 5432. Tests used
only generated `agent_orchestrator_test_*` namespaces. The assigned matrix used
cached offline verifier
`sha256:ca1f1d34f42312105bad1169961bd416ca5b6b165ebc3fb5fdd62e026853bf46`.

Cleanup audits found zero test schemas on both databases, including after the
failed assigned attempt. No runner test containers remained. The temporary PG19
container was removed; all owner services and application data/schema/config were
preserved. Migration17 was not applied. No native models or real GitHub publication
were invoked. The owner later requested a PR for the tests and investigation record.

### Owner triage decision

After reviewing the investigation, the owner explicitly requested closing #42
because the original quota-tail failure had not recurred. Issue #42 was closed
with that rationale; this supersedes the earlier recommendation to keep it open.
No production quota fix is claimed. Reopen on recurrence with the original
assertions intact. The subsequent #57 heartbeat fix was merged separately. #45 was later
closed after non-reproduction, with its root cause still unconfirmed.
