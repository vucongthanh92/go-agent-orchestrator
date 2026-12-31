# Multi-project mock workspace — issue #38

## Start and explore

From this branch/worktree:

```sh
cd web
npm ci
npm run dev
```

Open http://localhost:5173/preview/tasks/mine (the old `/my-tasks` link redirects). The workspace adds a **Demo member** selector
and a **Project scope** selector. These select a synthetic persona and permitted
fixture projects, not an authenticated user or actual permissions.

The fixture has 8 tasks in 3 projects across 2 organizations:

| Project | Organization | Membership |
|---|---|---|
| Credit Engine | Acme Studio | An: Lead, Binh: Developer |
| Billing Portal | Acme Studio | An: Developer, Chi: Lead |
| Developer Docs | Northwind Lab | Binh: Lead, Chi: Viewer |

1. Choose An and **All permitted projects**. My Tasks shows An's assignments in
   Credit Engine and Billing Portal; requesting/approving other work does not
   make it an assignment.
2. Choose Binh. My Tasks now shows his assignments in Credit Engine and Developer
   Docs. The scope resets to all permitted projects when changing persona.
3. Choose Credit Engine in **Project scope**. This opens the shared **Project
   tasks** list, including other members' work. Filter by assignee/status or
   search by task ID/title; **Clear filters** keeps the current persona/project.
4. Open **Prevent duplicate event credits**. Inspect requester, assignee,
   designated approver, your illustrative project role, criteria and run history.
   A task can have zero or several runs; they are separate concepts.
5. Reload the detail route. Project/task context and persona are in the URL.
   Browser back restores earlier list/filter URLs. Switching projects navigates
   to that project's task list, never relabels the existing task.
6. Try `/preview/projects/docs/tasks/DC-301?user=an`: the detail is unavailable. A mismatched
   project/task pair is also unavailable. Invalid project scope is not silently
   broadened to all projects. Valid shared-project tasks are visible even when
   assigned to another member; My Tasks is a convenience filter.

## Source and behavior

- `web/src/features/workspace/fixtures.ts`: typed synthetic members/projects/tasks.
- `useWorkspace.ts`: derives persona and project scope from query parameters.
- `WorkspaceSwitcher.tsx`: controlled selectors and explicit navigation.
- `web/src/pages/TasksPage.tsx`: shared list for My Tasks/project tasks, URL filters,
  result count, empty state and membership summary.
- `TaskDetailPage.tsx`: resolves project + task together and shows separate human
  responsibilities and illustrative execution history.

Query parameters carry only demo UI preferences. Unknown persona defaults to An;
unknown/inaccessible project scope produces an unavailable state. All fixture
source ships to the browser: membership filtering **is not security**. Production
requires server-derived identity, scoped list/detail queries and action/artifact
checks in Go. No task assignment API, real approvals, persisted edits, provider
calls, metrics or actual GitHub URLs are introduced. Real action buttons remain
disabled. The standalone interactive workflow retains its own fixture and does
not mutate these tasks. Learning React stays in repository docs, not the UI.

## Learning note

Concept → file → exercise → verification: controlled URL filters in `TasksPage`
combine derived data with React Router search parameters. Try adding a synthetic
queued task with a valid project/member, then verify it appears only in the
correct project and assignee's My Tasks. Run `npm run check` and the Playwright
suite; do not replace API authorization with client filtering.

This branch builds on the local issue #37 prerequisite commit, which preserves
the interactive demo and Learning React UI removal. No publication is implied.

## Executed validation

- `npm ci --offline --no-audit` with task cache: passed; lockfile unchanged.
- `npm run check`: passed: formatting, lint, 12 unit cases, typecheck and build.
- `npm exec -- playwright test`: final run passed, 8 desktop/mobile cases against
  Go embedded assets. An earlier run exposed an exact-label mismatch in the
  Assignee selector; the label association was corrected without removing the
  flow assertion. Final screenshots were inspected at both viewport sizes.
- `go test ./... -count=1` and `go vet ./...`: passed.
- `go test -race ./... -count=1`: failed in the existing
  `TestSessionObserverFailureStopsRuntime` with `Stopped:false` / stop unconfirmed,
  tracked in issue #35. No Go/runtime files or assertions changed here; full
  repository validation is not green. No rerun is claimed as a runtime fix.
- `git diff --check`: passed. Vite returned HTTP 200 for My Tasks, the task list
  and a task detail on loopback port 5173 and is left running for owner review.

Go/browser caches remain task-owned temporary files. No database migrations,
model requests, external publication or deployment were performed.
