# Web foundation — issue #34

The owner supplied the Warm Editorial reference and approved this stack after
PR #33. This issue establishes a small, readable web codebase and learning path.
It does not implement every mockup screen, production authentication, model
execution or the application/PostgreSQL appliance.

Issue #107 replaced the Warm Editorial palette, the shell and the route map. For
the current UI, read [the dashboard guide](dashboard.md). The stack, build and
authority decisions below still apply; the route and scope notes describe #34.

## Decisions

| Area | Choice and reason |
|---|---|
| Source | `web/` in the existing Go repository; one reviewable API/UI version |
| UI | React + TypeScript; small typed components and explicit data flow |
| Build | Vite; development server locally, static assets for Go in production |
| Styling | CSS Modules + shared CSS variables in `styles/tokens.css` |
| Routing | React Router declarative mode; browser URLs, no additional SSR server |
| Async data | TanStack Query; query cache separated from local component state |
| Testing | Vitest/Testing Library for behavior; Playwright against the actual embedded Go server |
| Formatting | Prettier + ESLint; readable, consistent examples for learning |
| Fonts | Local Fontsource assets for Inter and JetBrains Mono; licenses ship with the bundle |
| Deployment | Optional `go:embed` build tag; Node is a development/build dependency, not a runtime service |

Versions are pinned in `web/package.json` and `package-lock.json`. The tested Node
version is in `web/.node-version`. TypeScript 6.0.3 is intentional: the selected
TypeScript ESLint release supports `<6.1`, so choosing TypeScript 7 would create
an unsupported peer combination. Dependency upgrades require compatibility
checks, not an automatic `@latest` substitution.

## Scope of this slice

- Workspace, run-detail, learning and settings-placeholder routes.
- Explicit synthetic preview fixture, local async query boundary and loading/error
  states. Unknown IDs do not become a fabricated run.
- Accessible navigation, route-change focus, mobile layout and disabled owner
  decision buttons with an explanation. No API mutation or local run-version update.
- Go asset serving, SPA deep-link fallback, missing-asset handling and same-origin
  API isolation; default Go builds remain independent of frontend output.
- Local development/build/check instructions and Vietnamese React learning notes.

The mockup's old PR numbers, CI counts, monetary-looking usage and lease values
are not copied as live telemetry. Run reference, CI identity and repository target
remain separate concepts. The preview has no authenticated session, provider
connection, publish action or external notification delivery.

## Source map

```text
web/
  src/
    main.tsx                 browser entry and providers
    app/                     routing, shared shell, provider composition
    components/              small presentational components and local disclosure
    features/runs/           typed preview model, data adapter and query hook
    pages/                   route-level composition
    styles/                  global tokens and base rules
    test/                    DOM test setup
  e2e/                       real-browser behavior and Go boundary checks
  public/                    local icon and font license notices
  assets*.go                 optional Go embed bridge (not frontend business logic)
  package*.json              exact direct dependencies and reproducible lockfile
internal/webui/              static/SPA HTTP boundary
cmd/web-preview/             read-only Go preview, no database
cmd/api/                     existing API plus optional embedded frontend
```

Follow `main.tsx -> AppProviders -> BrowserRouter -> App -> AppShell -> Outlet`.
The sample run follows `SampleRunPage -> usePreviewRun -> getPreviewRun`, with props
flowing down into `RunDetail`, `WorkflowTimeline` and `StatusBadge`.
`GovernanceInspector` owns only its explanation toggle. Future API adapters replace the fixture boundary rather
than put network calls and authority rules in every component.

## Runtime/build boundary

```mermaid
flowchart LR
    Source[React / TypeScript / CSS] --> Vite[Vite build]
    Vite --> Dist[web/dist]
    Dist --> Embed[Go build: -tags webassets]
    Embed --> Binary[Go binary: UI and API]
    Browser[Local browser] --> Binary
    Binary --> API[Existing authenticated /v1 handlers]
```

`web/dist` and `node_modules` are generated and ignored. Build tags solve the
chicken-and-egg problem: ordinary Go tests/API builds use the disabled-assets
implementation and need no Node build. A `webassets` build embeds `dist`; compile
it only after `npm run build`. Do not commit a placeholder dist or generated
bundle to make ordinary Go compilation work.

The root `go.mod` also has `ignore ./web/node_modules`, supported by the pinned
Go toolchain. Some npm packages contain Go source; `.gitignore` does not stop
Go package discovery. This keeps `go test ./...` and vet scoped to our module's
code without changing the required commands or skipping application tests. It
does not introduce a second Go module.

Go serves HTML with no-cache and hashed `/assets/` files with immutable caching.
API `/v1` paths and health routes always retain their existing handler, including
unknown API paths. Missing scripts/styles return 404, not SPA HTML. Static routes
are GET/HEAD only; directory listing/path traversal are denied. CSP permits only
local resources. Production assets are self-contained; no CDN/fonts fetch is
needed after build.

`cmd/web-preview` serves read-only preview at http://127.0.0.1:8081/preview with no database/API.
`cmd/api` optionally serves the same bundle on its existing loopback port when
built with the tag, while retaining database/auth requirements. The preview UI
still says API not connected until a later slice actually implements its client.
The database-only Compose and M6 supervisor/appliance are unchanged.

## API and authority boundary for the next slices

| UI need | Current backend / remaining work |
|---|---|
| Run status, proposal, evidence, operations | Existing scoped GET routes by known run UUID |
| Owner plan/tests approval and cancel | Existing version/digest-bound POST routes; integrate only with authenticated identity |
| Publish authorization | Existing POST records authorization; actual publisher remains separate |
| Usage | Existing per-project/current-user dispatch usage GET |
| Organization/project/task browsing | Listing/discovery contracts are not implemented; design before adding selectors |
| Settings/member overview | Some writes exist, but complete read/list contracts are missing |
| Lease/fence inspector | Current RunStatus does not expose all mockup telemetry; add a scoped DTO before display |
| Real diff, CI and PR history | Do not invent from sample IDs; agree read APIs and authorization first |

No frontend-only security decision can approve, publish or release a lease.
Future mutations must use current server data, disable duplicate submission,
report pending/error explicitly and never optimistically mark approval complete.
A 409 requires re-fetch and renewed human review; do not automatically retry a
stale approval. Use actual server payloads, not the preview view model, for API DTOs.

All `VITE_*` values are public build inputs. No token/provider key/DB URL belongs
there, in assets, fixtures, browser logs or a committed `.env` file. Browser auth
and session handling are a later scoped design; this foundation stores no tokens.
Render model/repository text as escaped React content, not `dangerouslySetInnerHTML`.

## Learning and implementation sequence

1. **W0 / #34:** foundation, preview, tooling, Go asset boundary and learning docs.
2. **W1:** authenticated read-only runs/evidence and API discovery gaps; loading,
   empty, unauthorized, offline and not-found states.
3. **W2:** owner actions with exact-version requests,409 handling and no optimistic
   authority. Keep publication execution separate from authorization.
4. **W3:** project/org navigation, supported policy/access read/write contracts.
5. **W4:** appliance packaging, browser onboarding, persistence/restart/backup
   acceptance. Do not silently include this in the frontend foundation.

For each slice explain the React concept in Vietnamese, identify the real source
file, make a small change and run its user-visible checks. See
[React learning path](react-learning.vi.md) and [developer commands](../../web/README.md).

## References

- [Owner's design files](reference/README.md) are examples, not instructions or live facts.
- [React + Vite starting point](https://react.dev/learn/build-a-react-app-from-scratch)
- [Vite production build](https://vite.dev/guide/build.html)
- [React Router modes](https://reactrouter.com/start/modes)
- [TanStack Query](https://tanstack.com/query/latest/docs/framework/react/overview)
- [Vitest environment](https://vitest.dev/guide/environment)
- [Go module ignore directive](https://go.dev/ref/mod#go-mod-file-ignore)
- [Existing local-first target](../local-first.md)

## Check evidence

See [validation results](validation.md), including the existing process-control
verification blocker tracked separately in issue #35. Web checks are green;
repository-wide unit verification is not yet consistently green.
