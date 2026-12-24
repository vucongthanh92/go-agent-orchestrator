# go-agent-orchestrator: technical specification v0.1

**Status:** proposed baseline for review, 2026-12-24. No implementation, infrastructure, credentials, commits or PRs are included in this package. The target repository is https://github.com/vucongthanh92/go-agent-orchestrator. The documents are in English to serve as the repository's source of truth and support a portfolio demo.

## Objective

Turn a well-scoped software ticket into an independently verified candidate change, optionally published as a draft pull request, while keeping a human in control of scope, acceptance criteria, resource consumption and final merge. Demonstrate this on synthetic Go code before accessing any real project. Courier can be an optional later example, not a dependency.

## Key decisions

- **Architecture:** one repository, one Go module, modular monolith; API and worker become separately scalable processes. Isolate execution in a runner per attempt. No need for separate network services per agent role.
- **Local-first, cloud-ready:** start with a deterministic command; introduce Docker Compose and durable PostgreSQL in M2; later deploy a centrally managed instance. The system itself is not Codex Cloud.
- **Runtime:** OpenCode is the initial real adapter; use a deterministic fake for offline M1A. Codex can implement this project. A Codex runtime adapter is a later optional experiment, not required for the first demo.
- **Workflow:** planner proposes; owner approves; test author creates and freezes checks; developer makes candidate; independent executor and reviewer verify; scoped publisher creates draft PR only when permitted; human merges.
- **Limits:** one task per repository initially, finite retries, configurable timeout and quota. No automatic merge. No production secrets in runner. Fail closed when verification is uncertain.

## Document map

| File | Purpose |
|---|---|
| [../AGENTS.md](../AGENTS.md) | Instructions for Codex and future coding agents |
| [architecture.md](architecture.md) | Components, module boundaries, topology and decisions |
| [workflow.md](workflow.md) | State machine, approval, test gates, retry/cancel |
| [data-model.md](data-model.md) | Persistence, API, interfaces and configuration |
| [security.md](security.md) | Threats, permissions, quotas and deployment |
| [implementation-plan.md](implementation-plan.md) | Ordered tasks, tests, acceptance criteria and kickoff prompt |

## How to start with Codex

Review the specification, copy the files into the new repository (preserving its README), and start a separate coding task with the **M1A kickoff prompt** at the end of the implementation plan. Review its changes and evidence before authorizing M1B. A cloud coding environment and GitHub write access must be configured separately if you want Codex to publish; local Codex can work from a checkout. All code development and publication remain subject to the owner's instructions.

## First demo (M1A)

See the [README](../README.md#m1a-offline-demo) for the Go version, commands,
and expected exit codes.

1. Run one command with a synthetic fixture and fake runtime; the acceptance test must fail for the known broken base.
2. Approve the frozen test and planned change; the fake applies a controlled patch to a candidate workspace.
3. Run the exact same test against the candidate; confirm PASS from external test execution, then review the changed scope.
4. Display READY_FOR_PR, check counts, candidate identifier and elapsed time; no PR is published.
5. Run a timeout scenario; show NEEDS_HUMAN with no blind retry and no post-stop candidate writes.

The fake demonstrates orchestration and verification policy, not actual AI model capability or cancellation of a live OpenCode server.
