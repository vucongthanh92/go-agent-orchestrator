# L0 fixture deadline investigation — issue #45

## Baseline and scope

Main `1bfd17d` contains merged PR #58. Its PR Go/Web CI succeeded. The merge's
own CI is recorded separately below. Issues #57 and #55 were updated, and
investigation uses `issue/45/l0-fixture-deadlines` in a separate worktree. Earlier
uncommitted #42 diagnostics are preserved in the original worktree. #42 was
closed by owner triage, not a demonstrated production quota fix.

This is L0 only: no native providers, model billing, account configuration,
application data/migrations, publication or later milestone work. Original
fixture assertions and timeout values remain unchanged. Default suites skip
explicit live-provider opt-ins; PostgreSQL runs use only generated test schemas.

## Deadline boundaries inspected

The historical #45 symptoms were:

- `cli.TestNativePrivateHomeAndCommandBoundary`: deadline error, Stopped true.
- `opencode.TestGenerateTextOnlyContract/text`: deadline error, stopped true.

Those messages alone do not identify the expired phase or prove CPU contention.
There is an important distinction between their current budgets:

| Fixture | Current deadline path |
| --- | --- |
| Claude Native boundary fixture | `claude.New` configures 90 seconds for Generate. Its first `Generator.Preflight` creates a shared 5-second context for Native version/help processes and stop checks. Native Execute rechecks preflight under the outer request context before submitting the controlled process. |
| OpenCode text contract | The test supplies 5 seconds for all of Generate, including private workspace/config, version process, request process and output checks. |
| Native process supervisor | Maximum two minutes, capped by any earlier caller deadline; one-second WaitDelay and bounded teardown remain separate. |
| OpenCode supervisor | Maximum five minutes, capped by earlier caller deadline; bounded teardown may continue after cancellation to establish stop proof. |

The first native preflight can launch version/help subprocesses; Execute checks
again rather than caching authority. Removing this validation or extending its
deadline to obtain a green run is outside this investigation. Shell fixtures
use no real provider accounts. Correct stopped/deadline behavior does not imply
successful generation, and an unknown stop must remain quarantined.

## Experiment design

1. On unchanged main, run each historical fixture sequentially 30 times with
   `go test -json`, recording pass/fail and per-test elapsed time.
2. Run full unit and full race sequentially, then vet, using existing deadlines.
3. Once those finish, run one bounded historical-style overlap: full unit,
   full race and `TEST_CASE=assigned` PostgreSQL/Docker matrix together. This is
   an experiment, not a recommendation to run normal verification concurrently.
   There is no unbounded load generator or increased test count.
4. Record every failure or non-reproduction and clean temporary integration
   schemas/container. Keep #45 unresolved unless a demonstrated fix establishes
   closure or the owner makes a separate triage decision.

No provider/runtime code or existing test was edited. There is no candidate
behavior to compare against base until a root cause and proposed fix exist.

## Results

Environment: macOS ARM64, Go 1.27.5, eight logical CPUs reported. Existing module
cache `/private/tmp/go-agent-mod` and build cache
`/private/tmp/go-agent-build-cache` were used. Cache contents were not cleared;
these are warm-cache observations, not clean-machine release acceptance.

Sequential focused commands:

```sh
go test ./internal/provider/cli -run '^TestNativePrivateHomeAndCommandBoundary$' -count=30 -json
go test ./internal/provider/opencode -run '^TestGenerateTextOnlyContract$' -count=30 -json
```

The CLI fixture passed 30/30, max observed test duration 0.33 seconds. OpenCode
passed 30/30 for each of its three subcases; max text duration 0.28 seconds,
max whole-contract duration 0.96 seconds. These times are observations on this
machine, not guaranteed headroom or evidence of the historical cause.

Full `go test ./... -count=1 -json`, `go test -race ./... -count=1 -json`, and
`go vet ./...` passed sequentially. No historical #45 symptom recurred here.
Overlap and cleanup results are recorded below after completion.

### Bounded overlap result

All three overlapped commands exited zero: full unit, full race, and all three
assigned PostgreSQL/Docker scenarios. JSON timing showed:

| Check | Sequential focused max | Overlapped unit | Overlapped race |
| --- | ---: | ---: | ---: |
| Native boundary fixture | 0.33s | 2.63s | 1.90s |
| OpenCode text subcase | 0.28s | 2.45s | 2.27s |
| OpenCode whole three-subcase test | 0.96s | 4.19s | 5.22s |

The whole OpenCode test comprises three separately timed Generate calls, each
with its original five-second limit. A total test duration above five seconds
is not itself a deadline violation. Different experiment counts/cache activity
also mean these numbers are not a controlled causal estimate. The load-sensitive
elapsed-time increase is observed; the historical timeout and its root cause
remain unproven. No claim that #35/#57 fixes automatically resolved #45.

The experiment used these commands concurrently once, after sequential checks:

```sh
go test ./... -count=1 -json
go test -race ./... -count=1 -json
TEST_CASE=assigned sh scripts/test-postgres.sh
```

The PG script had explicit synthetic test configuration:
`TEST_DATABASE_URL=postgresql://dev:dev@127.0.0.1:55445/dev_db?sslmode=disable`,
`TEST_PG_DATABASE_URL=postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable`,
`TEST_PG_CONTAINER=gao45-postgres19` (`postgres:19.0`, tmpfs, host loopback), and
cached offline verifier
`GAO_VERIFIER_TEST_IMAGE=sha256:ca1f1d34f42312105bad1169961bd416ca5b6b165ebc3fb5fdd62e026853bf46`.
All schemas were generated `agent_orchestrator_test_*` namespaces. Cleanup audit
found zero remaining test schemas on PG19, temporary PG19 was removed and no
test runner containers remained. The owner's PostgreSQL/services and application
schema/configuration were preserved; no migration17 or other migration applied
to the application. No native provider/model calls or real GitHub writes occurred.

Main merge CI run 52314563265 was still in progress at final verification;
PR #58's completed successful CI is a separate observation. Local passes are
not substituted for the unfinished merge CI. No frontend changed; Web/browser
checks were not rerun in this investigation.

## Conclusion and review boundary

#45 is **not reproduced and not confirmed fixed** on this baseline. Keep it
open. There is no evidence-backed production patch in this slice; only this
investigation record and the L0 status link changed. If it recurs, capture the
specific phase (preflight version/help versus generation), elapsed time, parent
context state and bounded concurrent workload without logging secrets or raw
provider output. Do not weaken stop/containment assertions or extend deadlines
as an investigation shortcut. L0 and later release phases are not declared
complete. The investigation itself did not authorize publication or deployment.
The owner subsequently authorized publishing this record with issue #59.
