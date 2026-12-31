# Web development

React + TypeScript + Vite UI for the local orchestrator. Overview, Inbox, Tasks,
Runs and Settings read the local Go API after GitHub sign-in or, for the Inbox,
[a one-time pairing code](../docs/web/inbox.md). **Synthetic preview** screens under
`/preview` use fixtures only. See [the dashboard guide](../docs/web/dashboard.md).
Source stays in this Go repository; production assets are optionally embedded
in Go. No Node server is needed at runtime.

## Start here

Use the Node version in `.node-version` (tested with Node 26.5.0 / npm 11.17.0).
Install the compatible versions locked in `package-lock.json`:

```sh
cd web
npm ci
npm run dev
```

Open `http://127.0.0.1:5173`. Vite provides hot reload. Routes under `/preview` make no
API requests and need no database, provider credentials or token. Dev proxy rules
for `/v1`, `/healthz`, `/readyz` target the existing Go API on 127.0.0.1:8080 for
the other screens.

Read [the Vietnamese React learning guide](../docs/web/react-learning.vi.md)
alongside [the architecture and scope](../docs/web/foundation.md).

## Checks

```sh
npm run check          # formatting, ESLint, Vitest/Testing Library, typecheck, build
npm run test:watch     # interactive unit-test iteration
npm run format        # format readable source before review
npm exec playwright install chromium
npm run test:e2e      # build, then Chromium tests against the real Go preview server
```

Go 1.27.5 must be installed for the browser tests. They start a fresh Go server on
127.0.0.1:8081; stop any existing process on that port first. Tests cover desktop
and mobile Chromium. They do not call models or require PostgreSQL. On Linux,
Playwright's browser setup may also require `install --with-deps chromium`.
Screenshots/traces live under ignored `test-results/`.

Direct Go checks from repository root:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
# Only after npm run build in web/:
go test -race -tags webassets ./internal/webui ./web -count=1
```

## Serve the built app with Go

```sh
# From web/:
npm run build
npm run serve:go
```

Open `http://127.0.0.1:8081`, including a direct URL such as
`/preview/runs/preview-credit-01`. This command serves an embedded read-only preview with
no database/API. It must not show CONNECTED or enable owner actions.

For an existing authenticated backend, build assets first and start the ordinary
API with the optional tag, from the repository root:

```sh
DATABASE_URL=... API_AUTH_MODE=team go run -tags webassets ./cmd/api
```

The API keeps its database/auth requirements and loopback address. Frontend GETs
use the SPA fallback; `/v1` and health routes retain their original behavior.
Default Go builds without the tag need no frontend output. The root Go module
ignores `web/node_modules` during package discovery, so third-party Go files
inside npm dependencies are not treated as application packages.

For a binary without Node at runtime:

```sh
# Repository root; web/dist must already exist.
go build -tags webassets -o /tmp/orchestrator-web-preview ./cmd/web-preview
/tmp/orchestrator-web-preview
```

## Where to work

- `src/main.tsx`: React entry, local fonts, router and providers.
- `src/app/`: shared layout and route tree.
- `src/components/`: small typed presentation components.
- `src/features/records/`: live task and run lists read from project history.
- `src/features/runs/`: run detail, workflow timeline, inspector and sample runs.
- `src/pages/`: route composition; sample screens are in `src/pages/preview/`.
- `src/styles/`: shared design tokens and base styles.
- `e2e/`: browser checks against Go, not just the Vite dev server.
- `assets*.go`: optional build-tagged embed bridge.

Use CSS Modules for component styling and shared variables for the
palette. Fonts are self-hosted through Fontsource; redistributed licenses are
in `public/licenses/fonts.txt`. The Go gopher logo is
`public/favicon.svg`, credited in `public/licenses/images.txt`. No Google Fonts/CDN requests occur at runtime.

Do not put credentials in `VITE_*` values: they are public bundle inputs. There is
no token storage or login in this foundation. Do not add optimistic approvals,
local state-version increments, invented telemetry or automatic publish actions.
API request/DTO/auth work belongs to the next explicitly scoped slice.

Recorded results and the existing repository-wide runtime-test blocker are in
[web validation](../docs/web/validation.md).

## Interactive mock workflow

Open `/preview/demo` after `npm run dev`, or select **Interactive demo** in the menu. Create a synthetic task, confirm plan/test gates, simulate each
execution step and preview a draft. Reset/cancel are local-only. Reloading or
leaving the page clears state. No API or model requests are made.
See the [localhost walkthrough](../docs/web/local-demo.md).

## Multi-project workspace

Visit `/preview/tasks` or `/preview/tasks/mine`. Use **Project scope** to explore the
sample projects, filter work and open task details. Membership filtering is illustrative, not authentication or authorization.
See [multi-project walkthrough](../docs/web/multi-project-demo.md).

## Tokens and budgets preview

Open `/preview/usage` for mock per-project agent usage, configured remaining token budgets
and reset history. Task details include per-agent/per-run consumption. Provider
quota remains unknown; reset history is illustrative and has no action button.
See [token usage walkthrough](../docs/web/token-usage-demo.md).

## Real local Inbox

See [the Inbox runbook](../docs/web/inbox.md). Build assets, start the Go API with
`API_AUTH_MODE=team` and the exact loopback `LOCAL_UI_ORIGIN`, then issue a
project/lead-specific code with `cmd/ui-pair`. The UI never starts `gh` or a
model; forwarding stays in the trusted terminal. API source stats are receipt
history, not process liveness. `TEST_CASE=ui` exercises real PostgreSQL/browser
pairing and intake; the normal e2e suite skips those opt-in cases.
