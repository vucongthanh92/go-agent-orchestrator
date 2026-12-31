# Interactive localhost demo — issue #37

This slice extends the read-only foundation with an explicitly simulated workflow.
No API, database, credentials, runtime, repository writes or GitHub publication
are involved. The original read-only run remains available at
`/preview/runs/preview-credit-01`.

## Start locally

Use the Node version in `web/.node-version` and npm from `web/package.json`.
From the repository root:

```sh
cd web
npm ci
npm run dev
```

Open http://127.0.0.1:5173/preview and select **Start interactive demo**, or visit
http://127.0.0.1:5173/preview/demo directly. Vite listens on loopback only; Ctrl+C stops it.
If port 5173 is already occupied, stop the server you own or choose another port
with `npm run dev -- --port 5174`. There is no database setup or login step.

## Walkthrough

1. Choose one of the two synthetic projects and enter a task title. The scenario
   remains the duplicate-credit fixture; the title does not generate new work.
2. Create the demo task. Review the planner scope and check the local confirmation
   before selecting **Simulate plan approval**.
3. Inspect the synthetic acceptance cases, confirm separately, and simulate test
   approval. The previous confirmation never carries across a gate.
4. Simulate implementation, independent verification and review one step at a
   time. These buttons update display state; they do not run commands.
5. Review the publication checkpoint, confirm, then simulate draft publication.
   The draft preview has no real GitHub URL, and offers no automatic merge.
6. Reset to start again. Alternatively, cancel before completion: the demo closes
   without claiming that any actual runtime was stopped.

All state is in React memory. Reloading or leaving the demo route resets it.
Nothing is stored in localStorage. Activity entries describe simulated user
steps, not audit evidence. The backend remains authoritative for all real gates.

## React learning slice

- **Concept:** `useReducer` represents a small state machine; actions describe
  intent, and a pure reducer calculates the next display state.
- **Files:** `src/features/demo/model.ts` owns transitions; `src/pages/preview/DemoPage.tsx`
  uses controlled inputs and renders state; the CSS Module owns responsive layout.
- **Exercise:** add explanatory copy to a stage or add another synthetic project.
  Keep gate confirmations separate and terminal runs closed.
- **Verify:** `npm run check`, then `npm run test:e2e`. The new tests traverse the
  complete mock flow, gate resets, cancellation, reload, mobile layout and absence
  of API/external requests. Existing read-only preview checks remain intact.

See the [Vietnamese React learning guide](react-learning.vi.md) for a guided
exercise and [foundation](foundation.md) for the future API/Go deployment boundary.

## Local validation evidence

On branch `issue/37/local-ui-demo`, based on merged PR #36 (`a4047b7`):

- `npm ci --offline --no-audit` with the existing task cache: passed.
- `npm run check`: passed (format/lint, 5 unit cases, TypeScript, Vite build).
- `npm exec -- playwright test`: passed, 6 desktop/mobile Chromium cases using
  the actual Go embedded server. Screenshots inspected; no horizontal overflow
  or API/external requests in the mock flow.
- `go test ./... -count=1`: passed.
- `go test -race ./... -count=1`: passed.
- `go vet ./...`: passed.
- Running Vite: `/`, `/demo`, and transformed demo TSX returned HTTP 200 on
  `127.0.0.1:5173`.

Go caches and Playwright browser files were kept in task-owned temporary paths.
These successful Go runs do not establish a fix for the separately tracked
intermittent OpenCode stop-proof issue #35; no runtime code was changed here.
The Go browser-test server is stopped after testing; Vite is intentionally left
running for the owner. No push, PR, migration or provider call in this slice.

## Owner clarification: workspace and team navigation

The owner requested removing React learning from the product UI. The learning
route, navigation entry and home-page learning promotion are removed; learning
documentation stays in the repository.

The next proposed UI organization (not implemented in this single-run demo) is:

- Organization/project switcher with an explicit “all permitted projects” view.
- “My tasks” across memberships, grouped/filterable by project, state and assignee.
- Project task list/board and task detail with separate execution runs/history.
- Task requester, accountable assignee and designated approver displayed separately
  from agent execution roles. Assignment does not grant approval authority.
- Team project membership and roles control what a user may view or change.
  “My tasks” is a convenience filter, not an access-control boundary. The API must
  authorize every query/action/artifact and prevent cross-project access.
- Explicit project context and task/run identifiers in creation and detail views;
  no implicit moves between projects or mixing an agent profile with a human role.

This design retains the local single-user priority while leaving team navigation
compatible with project-scoped backend authorization. Real team screens, task
assignment persistence and their API contracts require a separate implementation
slice; this document does not claim they already exist.

## Local owner direction — issue #44

The preview now uses one fixed synthetic owner (An Nguyen). Demo member switching
is removed, and legacy `user` URL parameters cannot change that identity. Project
scope/filtering remains available. Real UI identity will come from the backend
session; login/onboarding and GitHub/Jira import are not implemented by this
preview. Team/cloud UX is deferred. See [the current onboarding design](../local-onboarding.md).
