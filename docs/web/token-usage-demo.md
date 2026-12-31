# Token usage and reset UI — issue #39

Run `cd web && npm ci && npm run dev` and open
http://localhost:5173/preview/usage. The **Sample usage** menu preserves the selected
persona/project. Changing project on this screen keeps the usage view.

## What the sample shows

- Task list: mock token total on each task.
- Task detail: total input/output, per-agent breakdown, per-run entries, task
  limit, reserved allowance and remaining allowance.
- Usage page: selected projects' totals and separate project-agent budget cards
  for Codex Primary and Gemini Assistant, including reset count/history and the
  next scheduled reset in a fixed sample window.

All numbers are synthetic, with a fixed UTC snapshot/window displayed. Source
is `web/src/features/usage/model.ts`; no provider account or backend is queried.
All supplied usage entries happen to be within the same window, so the demo
ledger also contains the complete task history. Zero means a known zero in this
complete fixture, not a rule to replace missing real usage with zero.

`total = input + output`

`remaining = max(0, configured limit - used - reserved)`

Overage is shown separately rather than allowing a negative remaining balance.
Reserved tokens are held allowance, not consumed tokens or a charge. Credit
Engine's mock run reservation is 2,000 tokens: 1,500 for Codex and 500 for Gemini.
It is the same reservation viewed by task and by agent; never add them twice.

Examples:

- CR-102: 6,200 used, 2,000 reserved, 12,000 task limit → 3,800 remaining.
- Credit Engine / Codex: 6,800 used, 1,500 reserved, 16,000 daily limit → 7,700
  remaining. Gemini: 1,800 used, 500 reserved, 6,000 limit → 3,700 remaining.
- BL-202: 4,400 used across current and previous cancelled runs. Cancellation
  does not erase consumed tokens.

Task budgets are lifetime budgets and do not reset. Project-agent budgets have a
scheduled daily rollover. Two resets appear in the retained mock history; that
is a historical count, **not** a number of provider resets still available.
The next scheduled reset is a fixed fixture timestamp, not a live countdown.
Rollover does not erase task/run ledger entries. There is no manual reset action.

Actual provider quota, subscription credits, remaining requests/reset allowances,
context-window capacity and billing cost are separate concepts. This slice shows
provider balance/reset information as **unknown/unavailable**. It does not claim
Codex or Gemini exposes a remaining-token API, nor that either subscription uses
these sample token limits. Unknown real usage must stay unknown; future provider
integration must retain completeness/provenance before deriving a balance.

Usage pages aggregate all permitted shared project tasks, not just assignments.
Client membership filtering remains illustrative: fixtures ship to the browser,
so actual authorization and quota enforcement must remain server-side. Agent
priority/mode never grants approval or publication rights.

## Learning and checks

The pure `totals` and `budget` functions derive displayed values from immutable
fixtures. `TaskUsage` receives a task ID as a prop, while `UsagePage` derives its
scope from React Router. Exercise: change a fixture reservation and verify both
views agree; never introduce a reset button that erases usage history.

Run `npm run check` and `npm run test:e2e`. Checks cover cancelled-run aggregation,
reserved allowance, over-budget clamping, scoped display, unknown provider quota,
reset disclosure and responsive navigation. The UI does not enforce backend
limits or change policy. This branch builds on local #38 commit `97b271f`.

## Executed validation

- `npm ci --offline --no-audit` with existing task cache: passed.
- `npm run check`: passed (format/lint, 15 unit cases, TypeScript, Vite build).
  An initial new unit query matched both the agent summary and hidden run detail;
  the selector was scoped to summary text and the numeric assertion retained.
- `npm exec -- playwright test`: passed, 10 desktop/mobile cases through the Go
  embedded preview; screenshots inspected. Scoped totals, reset history, cancelled
  run consumption, reload and absence of provider/API requests were checked.
- `go vet ./...`: passed.
- `go test ./... -count=1` and `go test -race ./... -count=1`: both failed in
  the existing `TestSessionObserverFailureStopsRuntime` (`Stopped:false`, process
  group stop unconfirmed), tracked in #35. No Go/runtime code or assertions were
  changed. Full repository verification is not green; no passing rerun is claimed.
- `git diff --check`: passed; running localhost `/usage` returned HTTP 200.

Temporary caches and local Vite server are used as in previous UI slices. No
provider calls, migrations, account changes, push, PR or deployment occurred.
