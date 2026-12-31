# Web dashboard (issue #107)

The web UI is a compact, light control-plane dashboard: a left sidebar, a top bar
with the active project, a centre column and, on run detail, a right-hand
inspector. This change is frontend only. It adds no Go code, endpoint, migration
or provider call.

## Routes

| Route | Content | Data |
|---|---|---|
| `/` | Overview: items that need the owner, recent runs, setup status | Local API |
| `/inbox` | Issue sources, incoming requests, request review | Local API |
| `/tasks`, `/tasks/:taskId` | Task list, new manual task, attempts | Local API |
| `/runs`, `/runs/:runId` | Run list, run detail and inspector | Local API |
| `/providers`, `/usage` | States that the browser API does not exist yet | None |
| `/settings` | Workspace Management: General, Repository, Integrations, Execution profile, History | Local API |
| `/login` | GitHub sign-in | Local API |
| `/preview/*` | Sample tasks, runs, usage and the interactive demo | Fixtures, no API request |

Workspace Management moved from `/` to `/settings`, and the manual task form moved
to **Tasks → New task**. `/onboarding` redirects to `/settings`, so the GitHub
callback is unchanged. Old sample links such as `/my-tasks`, `/demo` and
`/runs/preview-credit-01` redirect to their `/preview` address.

## Source map

```text
web/src/
  styles/tokens.css         colours, fonts and shadows
  components/               badge, tabs, page header, icons, empty/error/loading states
  app/                      routes, sidebar, top bar, old-link redirects
  lib/limit.ts              at most three API requests at a time
  features/session/         signed-in owner and active project
  features/records/         task and run lists, state labels
  features/runs/            run detail, workflow timeline, inspector
  features/inbox/           sources, request list, request review
  features/onboarding/      workspace settings forms
  pages/                    one component per route
  pages/preview/            sample screens
```

## Rules the UI keeps

- State labels come from the server's run state. An unknown state is shown by its
  raw name. A cancel request is shown as requested until the server reports
  `CANCELLED`.
- The approve, publish, retry, reassign and cancel buttons are always disabled, on
  live and sample runs, because the browser has no API for them. The last three
  appear only when a run needs a human.
- The active project comes from the server session. The top bar changes it through
  the existing `onboarding/active-project` endpoint.
- Opened tabs stay mounted. A form whose request has no confirmed result keeps its
  input and idempotency key.
- The Go boundary rejects more than four concurrent UI requests, so the browser
  queues its own at three.

## Missing browser APIs, for owner review

The owner cookie is limited to `/v1/ui`. The run, evidence, approval, publish,
cancel and usage endpoints need a Bearer token, which must not reach the browser.
The items below need owner-session endpoints with their own authorization review.
Nothing here has been implemented or simulated.

| Screen | Missing contract |
|---|---|
| Tasks | Task title and description for manual tasks; one task by ID |
| Runs | One run by ID, stage timings, provider and model per stage, draft PR link |
| Run detail tabs | Plan, frozen tests, diff, events or logs, verification evidence |
| Inspector | Version-bound plan and test approval, publish authorization |
| Run actions | Cancel, retry, role reassignment |
| Lease and stop telemetry | Lease expiry, fence value, stop confirmation |
| AI Providers | Provider status and role assignment |
| Usage | Dispatch usage and budget for the active project |
| Base commit field | Commit list for the target branch, and a check that a SHA exists |

Until a list API exists, task titles come from the loaded Inbox items. A task
without a matching item shows its short ID.

## Deferred

Dark mode, a Kanban board, charts and keyboard shortcuts are outside this issue.

## Check evidence

Run locally on this branch, rebased onto `7c1c091`:

| Command | Result |
|---|---|
| `npm run check` | Passed, 56 unit tests |
| `npx playwright test` | 18 passed, 4 skipped (opt-in live cases, run below) |
| `TEST_CASE=github-ui bash scripts/test-postgres.sh` | Passed, desktop and mobile Chromium with a disposable PostgreSQL |
| `TEST_CASE=ui bash scripts/test-postgres.sh` | Passed, paired desktop and mobile Inbox flow |
| `go vet ./...` | Passed |
| `go test ./... -count=1` and `go test -race ./... -count=1` | Passed |
| `go test -race -tags webassets ./internal/webui ./web -count=1` | Passed |

`e2e/layout.spec.ts` checks that no page scrolls sideways at 1344x756, 1440x900 and
390x844. It uses mocked API replies.

Not checked: real GitHub OAuth consent, the installed appliance, a real coding run,
Firefox, Safari and a screen reader.
