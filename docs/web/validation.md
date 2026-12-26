# Web foundation validation — issue #34

Base: merged main `736f896`; candidate branch `issue/34/react-web-foundation`.
Local tools: Node 26.5.0, npm 11.17.0, Go 1.27.5 on macOS arm64.

| Executed check | Result |
|---|---|
| `npm ci` in `web/` | PASS; reproduced dependencies from lockfile |
| `npm run check` | PASS: formatting, ESLint, 3 Vitest/Testing Library cases, TypeScript and Vite production build |
| `npm exec -- playwright test` after build | PASS: 4 desktop/mobile Chromium cases on the actual Go embedded preview server |
| `go test -race -tags webassets ./internal/webui ./web -count=1` | PASS |
| `go build -tags webassets -o /private/tmp/go-agent-web-api ./cmd/api` | PASS |
| `npm run dev -- --port 5175` | PASS: Vite started; index/transformed TSX returned HTTP 200; stopped after smoke test |
| `go test -race ./... -count=1` | PASS |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | NOT GREEN: existing OpenCode stop-proof test intermittently failed; see below |
| Local Markdown links / shell blocks / CI YAML / `git diff --check` | PASS |

Go caches were explicitly set to task-owned temporary paths. Playwright's pinned
Chromium was installed into a temporary browser cache. No database migration,
model request, GitHub publication, account configuration or deployment was run.
These results were collected locally before publication. Remote CI results
are reported separately on the pull request.

Browser checks cover responsive navigation, reload of a deep link through Go,
disabled authority controls, no preview API/CDN requests, missing API/assets 404
and non-GET UI 405. Desktop/mobile screenshots were visually inspected and are
in ignored `web/test-results/`. The test server was confirmed stopped afterward.

The root module now ignores `web/node_modules` for Go package discovery. A
third-party npm package includes Go source; that is not application code.
`go list ./...` was checked to include no `/node_modules/` package. Existing
project tests/commands and OpenCode assertions were not changed.

## Existing repository-wide verification blocker

[Issue #35](https://github.com/vucongthanh92/go-agent-orchestrator/issues/35)
tracks `TestSessionObserverFailureStopsRuntime`: after the synthetic observer
error, the adapter sometimes returns `Stopped:false` / process-group stop
unconfirmed. It remains fail-closed; no false successful stop is claimed.

The exact unchanged test was run on both main and candidate:

```sh
go test ./internal/provider/opencode -run '^TestSessionObserverFailureStopsRuntime$' -count=10
```

Failures reproduced on both, including runs with elevated process-inspection
permissions. Source diff for `internal/provider/opencode` is empty. Root cause
is not established, and a passing single rerun is not a fix. No runtime code,
assertion or acceptance snapshot was modified/skipped to make the web task pass.

The React foundation and its new Go asset boundary checks pass, but the complete
repository must not be described as fully green until #35 is resolved separately.
