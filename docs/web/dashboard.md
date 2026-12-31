# Web dashboard (issues #107 and #112)

The web UI is a compact, light control-plane dashboard: a left sidebar, a top bar
with the active project, and one page per menu entry. Issue #107 introduced the
visual style. Issue #112 applied the
[v2 navigation plan and mockups](ui/go-agent-orchestrator-ui-v2/UI-REDESIGN-PLAN-V2.md).
Both are frontend only. They add no Go code, endpoint, migration or provider call.

## Vocabulary

| Word | Meaning | Today |
|---|---|---|
| Ticket | A request received from GitHub Issues or Jira | An Inbox item |
| Task | One internal piece of work | At most one per ticket, or created by hand |
| Run | One attempt to finish a task | The first run is queued when the task is created |

The v2 plan wants a planner to propose several tasks per ticket, and an approval
that does not start a run. The server does neither yet. The UI says so on Inbox,
Tasks and Runs instead of imitating it.

## Routes

| Route | Content | Data |
|---|---|---|
| `/workspace` | Organization tree; project tabs Overview, Members, AI context, Policies, Connections | Local API |
| `/inbox` | Tickets, ticket review, sources | Local API |
| `/tasks`, `/tasks/:taskId` | Task list, manual task form, attempts | Local API |
| `/runs`, `/runs/:runId` | Run list, execution pipeline and inspector | Local API |
| `/providers` | Provider cards and role table | Static names, status unavailable |
| `/usage` | Usage layout | Unavailable |
| `/settings` | General, Notifications, Runtime & storage, Security, Backup & restore, Appearance | Session only; the rest is descriptive |
| `/login` | GitHub sign-in | Local API |
| `/preview/*` | Sample tasks, task review, run, usage and the interactive demo | Fixtures, no API request |

`/workspace` keeps its selection in the URL: `manage` (project), `org` and `tab`.

Old links still work. `/` and `/onboarding` open `/workspace`, so the GitHub
callback is unchanged. `/settings?section=` opens the matching Workspace tab.
Sample links such as `/my-tasks` and `/demo` open their `/preview` address.

## Source map

```text
web/src/
  styles/tokens.css         colours, fonts and shadows
  components/               badge, tabs, metrics, page header, icons, page states
  app/                      routes, sidebar, menu counts, top bar, moved links
  lib/                      request limit (three at a time), safe counts
  features/session/         signed-in owner and active project
  features/onboarding/      organization tree, project panels and their forms
  features/inbox/           sources, sync, ticket list, ticket review
  features/records/         task and run lists, state labels, progress
  features/runs/            run detail, pipeline, inspector
  features/providers/       provider cards and panel
  features/settings/        settings tabs, sign out
  features/review/          sample of the planned task review
  pages/                    one component per route
  pages/preview/            sample screens
```

## Rules the UI keeps

- State labels come from the server's run state. An unknown state is shown by its
  raw name. A cancel request is shown as requested until the server reports
  `CANCELLED`.
- A number appears only when its data has loaded. Unknown is never shown as 0, and
  counts cover loaded records only.
- Run progress counts finished workflow steps. It is not a time or model estimate.
- The approve, publish, retry, reassign, cancel and **Plan ticket** buttons are
  always disabled, because the browser has no API for them.
- A project name in the tree makes that project active and opens its tasks.
  **Manage** opens its settings without changing the active project.
- Opened tabs stay mounted. A form whose request has no confirmed result keeps its
  input and idempotency key.
- The Go boundary rejects more than four concurrent UI requests, so the browser
  queues its own at three.

## Missing contracts, for owner review

The owner cookie is limited to `/v1/ui`. The run, evidence, approval, publish,
cancel and usage endpoints need a Bearer token, which must not reach the browser.
Each item below needs its own design and authorization review. Nothing here has
been implemented or simulated.

| Screen | Missing contract |
|---|---|
| Inbox: Plan ticket | Several tasks per ticket; planner proposals with acceptance criteria, dependencies, priority, points and the context and policy versions used |
| Tasks: review | Approve, request changes or reject a proposed task version. Approval must not queue a run |
| Tasks | Title and description for manual tasks; one task by ID; priority and estimate |
| Runs: start | Choose an approved task and queue a run, separately from creating the task |
| Runs | One run by ID, start and update times, provider and model per step, draft PR link |
| Run detail tabs | Plan, frozen tests, diff, events or logs, verification evidence |
| Run inspector | Version-bound plan and test approval, publish authorization, cancel, retry, reassignment, lease and stop telemetry |
| Workspace: Members | Member list, roles and invitations. Local v1 has one owner |
| Workspace: AI context | Versioned project instructions, and the version recorded on each run |
| Workspace: Policies | Policy revision history |
| AI Providers | Connection status, verified model list, role assignments per project |
| Usage | Usage by time, provider, project, role and run. The dispatch budget can be set but not read from the browser |
| Settings | Notification channel, runtime and storage status, backup and restore |
| Base commit field | Commit list for the target branch, and a check that a SHA exists |

Until a list API exists, task titles come from the loaded Inbox items. A task
without a matching item shows its short ID.

The first four rows change the data model and the workflow, so they come first.
Issue #111 covers owner retry, reassignment and cancellation on the server.

## Differences from the mockups

- The logo is the Go gopher, as the owner asked, not the "go" text.
- Mockup numbers, people, models and costs appear only under `/preview`, or not at all.
- Dark mode, a Kanban board and keyboard shortcuts are outside these issues.

## Check evidence

Run locally on the #112 branch, based on `2cadd34`:

| Command | Result |
|---|---|
| `npm run check` | Passed, 68 unit tests |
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
