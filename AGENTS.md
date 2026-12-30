# Agent instructions for go-agent-orchestrator

This repository is a Go-based orchestration platform for AI-assisted software development. The orchestrator owns task scheduling, verification, authorization and publication; external coding runtimes execute narrowly scoped jobs.

## Before coding

PR #24 completed the combined local M2–M5 fixture work and was merged by the
owner. New work follows the issue/branch rule below. Use `agent_orchestrator`
as the application database schema and `go run ./cmd/migrate` for tracked
migrations. Never apply raw migrations repeatedly to the application schema.
Integration schemas use `agent_orchestrator_test_*` and must be cleaned up
on success and failure; never run fixture tests in the application schema.

The owner supplied the Warm Editorial ZIP/image and approved the React web
foundation in issue #34. Stack: React + TypeScript + Vite, CSS Modules/design
tokens, React Router, TanStack Query, Vitest/Testing Library and Playwright.
Keep frontend source in `web/`; Go serves optional embedded build assets. This
authorizes the foundation/preview, not all API screens or the M6 appliance.
See [web scope](docs/web/foundation.md) and the owner-provided references.

The owner is learning React while building this project. Keep components small,
use clear English identifiers and explain new concepts in plain Vietnamese.
Provide a short concept -> actual file -> exercise -> verification walkthrough
for each new slice; maintain [the learning guide](docs/web/react-learning.vi.md).
Avoid unnecessary abstraction and comments that merely repeat code. Preview data
must be visibly labeled. No optimistic approval, fabricated telemetry, browser
secrets or model/provider calls from the frontend.

For each task, first create a corresponding GitHub issue to track its scope and progress. Work on a dedicated branch named `issue/{id_issue}/{name_issue}`, using the issue number and a descriptive name. If issue creation is blocked, stop before making task changes and report the blocker. Link related pull requests to the issue and keep its progress current.

Keep milestone plans, large stories and multi-slice implementation plans in the
GitHub Wiki. Link their tracking issues and PRs, and update scope, progress and
acceptance evidence as each slice lands.

Use `[Document]` + `documentation` for plans/design/progress, `[Bug]` + `bug`
for defects/investigations, and `[Feature]` + `enhancement` for implementation.
Use the repository issue templates and [issue conventions](docs/issue-conventions.md).
Closure without reproduction must state the owner triage decision and unknown
root cause; do not call it a verified fix. Keep issue IDs and evidence links stable.

1. Read [architecture](docs/architecture.md), [workflow](docs/workflow.md), [data model and interfaces](docs/data-model.md), [security and operations](docs/security.md), and [implementation plan](docs/implementation-plan.md).
2. Work on the requested milestone only. Check existing files, dependencies and Git status before editing. Preserve unrelated work and the existing README; do not overwrite it with a template. Do not treat examples as production credentials or deployed components.
3. State the intended changes and acceptance checks in the task summary. If a requirement conflicts with a safety invariant or approved scope, stop and explain. Do not invent provider endpoints; verify the installed/pinned runtime's official documentation and actual capabilities.
4. The first task is M1A (offline demo), not the entire roadmap. M1B requires separate approval for live runtime use, including billing and credentials.

## Engineering conventions

- One Go module (`github.com/vucongthanh92/go-agent-orchestrator`); modular monolith, separately deployed API and worker binaries in later milestones. Use standard library first; add focused dependencies only with a documented reason.
- Pass context across I/O boundaries, apply deadlines, return explicit errors, and keep dependencies behind small interfaces. Avoid global mutable state. Keep interfaces at consumers, package dependencies acyclic, and business rules independent of HTTP/database/runtime implementations.
- Use table-driven tests, deterministic fixtures, injected clocks/IDs as appropriate, and structured logs. Unit tests must not require internet, real credentials or LLM calls. Make integration tests opt-in and documented.
- For web changes run `npm ci`, `npm run check` and the documented Playwright smoke tests in `web/`; build assets before testing Go with `-tags webassets`. Default Go builds must keep working without Node or generated assets.
- Format with gofmt; run `go test ./... -count=1`, `go test -race ./... -count=1`, and `go vet ./...` when Go is available. Report exact commands, results and any unavailable checks; never claim success from an agent assertion or an omitted command.
- Do not silently relax approved acceptance checks, skip failing tests, or edit their immutable snapshot. Test against base and candidate when proving a regression. A reviewer must not edit candidate code in its review role.
- Never place production tokens, real user data, prompts containing secrets or credentials in source or logs; use synthetic fixtures and example configuration. Do not give a runner broad repository write permission or production access.
- No external pushes, PR creation, merge, deployment, paid calls or account configuration until explicitly authorized. Keep work on a dedicated branch/worktree when available. Never merge the orchestrator's own output automatically.
- If a runtime cannot be confirmed stopped after cancellation, quarantine the workspace and mark NEEDS_HUMAN, not success. Do not blindly retry ambiguous side effects.

## Definition of done

Deliver a small, reviewable diff; validate the entry point; record check evidence and outstanding risks; update affected docs. Required human approval belongs to the designated task owner. Only a verified candidate may become READY_FOR_PR, and publication/merge remain separate actions. Do not go on to later milestones without explicit direction.

GitHub owner sign-in/onboarding (issue #48) uses a dedicated OAuth App and
`GAO_GITHUB_*` variables. Never consume ambient Courier `OAUTH_GITHUB_*`
credentials. Limit this slice to `read:user` and verified public repositories.
Preserve CLI pairing and existing project policy/budget/run records. See
[local login runbook](docs/github-login.md); real OAuth consent is a separate
owner-configured acceptance step from controlled offline provider tests.
