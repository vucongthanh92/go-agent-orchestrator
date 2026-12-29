# L0 stabilization — issue #55

## Baseline and review boundary

Baseline is main `ecb3f43`, the merge of PR #54. That PR's Go/PostgreSQL and
Web jobs passed. The merge's own CI is checked separately below. There were no
open PRs at kickoff. Archive/Restore and the owner-provided release plan are
already merged; do not rebuild them. Migration 17 remains unapplied to the
owner's application database by this work.

This slice is L0 only. Provider priority remains Codex, Claude Code, Gemini via
Antigravity (`agy`), then OpenCode. This is integration priority, never an
automatic fallback chain. Exact task-role bindings, human reassignment after
confirmed stop, fresh approval/evidence and the separate Go publisher remain
mandatory. No live models, credential/account changes, application data or
appliance implementation are authorized in this slice. The owner subsequently
authorized commit, branch push and a review PR for this first fix only.

## Gap and issue mapping

| Gap on current main | Reuse / scope | Release gate |
| --- | --- | --- |
| OpenCode observer cancellation can leave a live group member after initial SIGKILL | #35 was closed at kickoff and reopened after reproduction; #55 tracks this first fix for review | Repeated stop proof, no post-stop write, conservative unknown-stop behavior |
| Blocked-quota webhook tail sometimes remains QUEUED | Keep #42 open; exercise existing full-flow/assigned-role assertions unchanged | No executed exhausted work, no lost/double-settled quota |
| CLI fixture deadline symptoms under broad tests | Keep #45 open; sequential focused and broad checks, no increased deadlines | Reproducible cause/fix before closure |
| PostgreSQL dispatch failure surfaced as SASL authentication / context canceled | Historical CI 52219100050, TestChangedPRHeadInvalidatesEvidence; track evidence in #55, no diagnosis from error text alone | Repeat PG19 failure paths without masking errors |
| Local appliance and recoverable installation | Existing local-first design; L1 follow-up after L0 review | Docker-only ARM64, readiness, shutdown, backup/restore still unverified |
| Private repository/source sync and usable real task UI | Reuse #44, #41 and existing workspace/Inbox contracts; L2/L4 follow-ups | Private read/publish grants, sync/backfill, real approvals/usage UI pending |
| General repository workflow and native providers | Reuse #41; L3 follow-up | Native Codex text-only contract, Linux auth, separate Antigravity adapter and constrained online Developer pending |

Existing routing has a generic preflight-only fallback API. The assigned worker
uses exact bindings. The release policy disallows silent preflight substitution
as well; inspect every future composition path before enabling it. Legacy Gemini
fixtures do not establish Antigravity support. Mock publication and fixture
checks do not establish real-repository release acceptance.

## First fix: repeated termination inside the existing stop deadline

On unchanged main, the observer fixture passed 10 ordinary elevated invocations,
but race runs failed 13/20 in the restricted context and 21/30 outside it.
Temporary diagnostics outside the restricted context found a group member in
`S` state with a successful process listing on six failing invocations. These
were executable sleeping processes, not only zombies or denied `ps` access.
Diagnostics captured only fixture group IDs/states and were removed.

The single group signal can race process creation: a child may become visible
after that signal while its parent is being killed. The old stop loop only
observed for one second, then checked zombies. The candidate re-sends SIGKILL to
the owned process group during that same one-second loop. Signal errors remain
unconfirmed; there is no extended deadline, relaxed assertion, forced success or
change to quarantine/quota logic. Existing zombie inspection remains fail-closed.
Process groups still cannot contain descendants that leave the group; untrusted
Developer/Test execution continues to require the separate Docker boundary.

A new regression models a surviving member missed by the initial signal. Its
late-write assertion fails against unchanged main and checks termination on the
candidate. Cleanup kills only its own group and waits for its direct child.
The existing observer/cancellation assertions are unchanged.

## Verification

Evidence is recorded after checks complete. A passing rerun does not close
#42/#45 or establish repeatable release readiness. Owner review is required
before publishing this slice or proceeding to another L0 fix/L1.

### Observed results for this candidate

Environment: macOS ARM64, Go 1.27.5; module/build caches under
`/private/tmp/go-agent-mod` and `/private/tmp/go-agent-build-cache`. No native
provider credentials or live-call variables were supplied.

| Command / check | Observed result |
| --- | --- |
| `go test -race ./internal/provider/opencode -run '^TestSessionObserverFailureStopsRuntime$' -count=30 -v` | Candidate 30/30 pass; elevated base 21/30 failures |
| `go test ./internal/provider/opencode -run '^TestStopProofTerminatesSurvivingGroupMember$' -count=1 -v` against base implementation | Fails at late-write assertion; candidate implementation restored afterward |
| `go test -race ./internal/provider/opencode -count=5` | Pass; includes new regression and unchanged observer/text/deadline/cancel checks |
| `go test ./internal/provider/cli -run '^TestNativePrivateHomeAndCommandBoundary$' -count=10 -v` | 10/10 pass; #45 not reproduced or declared fixed |
| `go test ./... -count=1` | Pass |
| `go test -race ./... -count=1` | Pass |
| `go vet ./...` | Pass |
| `npm run check --prefix web` | Pass, 36 tests plus formatting/lint/types/build |
| `npm exec --prefix web -- playwright test --config web/playwright.config.ts` | 14 pass, four opt-in cases skipped; no UI implementation changes |
| `SANDBOX_TEST_IMAGE=busybox@sha256:5b0da975d434fb4475a57a353c505122dffbe8b066b7414a3a4391e20bc41028 go test -race ./internal/runner/sandbox -run '^TestDockerIsolationAndCancellation$' -count=1 -v` | All seven scenarios pass, including detached descendants, timeout and uncertainty |
| `sh scripts/test-postgres.sh` with PG19 test configuration below | Full matrix pass, including #42 tail assertions, changed-PR-head path, worker OpenCode cancellation and unknown-stop quota retention |
| Cross-built Linux ARM64 OpenCode test binary in Debian verifier | Ten repetitions of observer cancellation, surviving-member regression, group cancellation and zombie parser all pass (40 cases); non-race cross-build |
| Main CI run 52256914803, merge ecb3f43 | Both jobs passed; this is baseline CI, not unpublished candidate CI |

PG19 used a temporary container `gao55-postgres19` (`postgres:19.0`), host
loopback port 55441, and tmpfs database storage. The script received
`TEST_DATABASE_URL=postgresql://dev:dev@127.0.0.1:55441/dev_db?sslmode=disable`,
`TEST_PG_DATABASE_URL=postgresql://dev:dev@127.0.0.1:5432/dev_db?sslmode=disable`,
`TEST_PG_CONTAINER=gao55-postgres19`, and cached verifier
`GAO_VERIFIER_TEST_IMAGE=sha256:ca1f1d34f42312105bad1169961bd416ca5b6b165ebc3fb5fdd62e026853bf46`.
All schema names were generated test namespaces; the script cleaned them on
exit. Audits found zero remaining test schemas on PG19 and the owner's PG16;
the temporary PG19 was removed. No test containers remain. The owner's PG16,
other services, application schema and private configuration were preserved.

The Linux binary was built with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c`
and mounted alone, read-only, into the cached Debian verifier image above.
The container had no network, credentials, host repo or Docker socket; read-only
root, executable temporary fixture directory and finite CPU/RAM/PID limits.
Initial BusyBox harness attempts exposed two environment limits: Docker's default
tmpfs is noexec (fixture scripts could not start), then BusyBox `ps` lacked the
existing `-axo pgid=,stat=` interface. The latter correctly remained unknown-stop;
Debian/procps was used for supported Linux verification. Minimal Linux images
without the required observer remain unsupported for this stop-proof path.

#35 was reopened with reproduction evidence; #55 tracks this local candidate.
#42/#45 remain open. The historical PostgreSQL failure was not reproduced; no
quota, fixture deadline or database-context fix is claimed. A clean candidate
run and baseline CI do not complete L0's repeated-release stability gate.
Next review slices should investigate those paths independently, without
broadening this patch. No application migration was performed. Publication of
this first fix is separately owner-authorized; merge remains a human decision.

## Next scoped L0 fix after PR #56

Main `77c0d2b` contains PR #56; its PR/main CI passed. The owner closed #42
because its original quota-tail failure was not reproduced; that decision does
not establish a production quota fix. Issue #45 remains unresolved.
[Issue #57 heartbeat cancellation](l0-heartbeat-cancellation.md) now tracks a
separately reproduced worker race: deliberate heartbeat shutdown can make the
cancellation probe return context.Canceled and prevent completed-step persistence.
This slice retains real errors, cancellation, fence, quarantine and quota gates.
Its evidence does not establish that every historical database failure shares
this cause. No later milestone is authorized. The owner separately authorized
commit, push and a PR for #57; merge remains a human decision.

## Final L0 acceptance review

Main `1bfd17d` and merge CI run 52314563265 are now confirmed green. The owner
closed #45 after non-reproduction, explicitly retaining unknown root cause,
as already done for #42. See [the acceptance matrix](l0-acceptance.md) for the
remaining gates, exact evidence boundary and milestone review status. No runtime
or assertion changes were needed for the final review. L1 is not started.

Issue #59 separately records [issue conventions](issue-conventions.md) and new
GitHub issue templates; they become available after the owner merges that work.

## Quota-tail investigation evidence

The [#42 investigation record](l0-quota-tail.md) documents the controlled
contention test and the additional full-flow failure diagnostics. The original
intermittent failure did not recur end to end. Issue #42 was closed by owner
triage, and its root cause remains unconfirmed.
