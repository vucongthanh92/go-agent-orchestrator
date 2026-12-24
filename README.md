# go-agent-orchestrator
A Go-based multi-agent orchestration platform designed to automate software development workflows, from task planning and code implementation to testing, code review, and pull request creation, with resource management and human-in-the-loop approval.

## M1A offline demo

Use Go 1.27.5. Once the toolchain is installed, the demo needs no network,
database, Docker, or credentials. The approval flag applies only to the built-in
synthetic plan and frozen test.

```sh
go run ./cmd/demo --scenario success --approve-fixture
go run ./cmd/demo --scenario timeout --approve-fixture
```

The success scenario reports `READY_FOR_PR` after the same acceptance test
detects duplicate credit on the base and passes on the candidate. The timeout
scenario reports `NEEDS_HUMAN` with reason `TIMEOUT`, matching base and
candidate IDs, and zero repairs. Both expected outcomes exit 0. Unexpected
outcomes or missing approval exit 1, and invalid arguments exit 2 when running
the compiled binary directly.

The demo runs only the built-in fixture from temporary directories. Its
synchronous fake runner and deterministic reviewer exercise workflow policy.
These results do not establish sandbox containment or live OpenCode cancellation.
