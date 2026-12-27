# Combined UI publication review — issues #37, #38, #39

Reviewed against main `a4047b7` before publishing `issue/39/token-usage-ui`.
This branch includes local prerequisite commits for #37 and #38 plus the #39
usage slice. Earlier walkthrough check records describe their own execution;
the results below are the final combined verification.

## Scope reviewed

- Sequential synthetic task-to-draft workflow with separate gate confirmations,
  cancellation/reset and no authority/provider requests.
- Multi-project/member selectors, assignment filtering, project task filters,
  explicit project/task detail resolution, unavailable/empty states and run history.
- Token arithmetic, reservations, cancelled-run consumption, scoped project-agent
  allowances, reset history and unknown actual provider quota.
- Removal of Learning React from product navigation/routes while retaining repo docs.
- Existing read-only preview and disabled real approval controls preserved.

All changes are frontend or documentation; Go source, migrations, dependency
manifests and lockfiles are unchanged from main. Fixtures are public browser
assets, not a production authorization boundary. Real authentication, task
mutation, quota enforcement, provider balances and the M6 appliance remain out
of scope. Static reset dates are explicitly labeled fixture values.

## Final executed commands

| Command | Result |
|---|---|
| `npm ci --offline --no-audit` with task cache | PASS |
| `npm run check` | PASS: format, lint, 15 unit tests, typecheck, Vite build |
| `npm exec -- playwright test` | PASS: 10 desktop/mobile cases against Go embedded preview |
| `go test -race -tags webassets ./internal/webui ./web -count=1` | PASS |
| `go test ./... -count=1` | PASS in final review run |
| `go vet ./...` | PASS |
| `go test -race ./... -count=1` | FAIL: known issue #35 below |
| `git diff --check` | PASS |

Go/browser/npm caches used task-owned temporary paths. No migration, provider
call or deployment was performed. The test preview process stopped at suite
completion; the local Vite server remains available for owner preview.

## Remaining repository-wide blocker

[Issue #35](https://github.com/vucongthanh92/go-agent-orchestrator/issues/35)
remains open. The final race suite failed in
`TestSessionObserverFailureStopsRuntime`: observer error yielded `Stopped:false`
and `OpenCode process group stop unconfirmed` / `synthetic journal unavailable`.
Earlier unit/race runs also reproduced it; it was previously reproduced on main.
The final unit pass does not establish a fix. No runtime source, test assertion,
acceptance snapshot or check command was weakened, changed or skipped.

Frontend and asset-boundary checks pass; the whole repository must not be
reported fully green. Remote CI results are independent and must be reviewed
on the PR. Human review and merge remain separate actions.
