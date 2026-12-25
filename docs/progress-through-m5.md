# Combined M2–M5 work

The owner requested that the remaining local fixture work through M5 stay in
PR #24, and subsequently reviewed and merged it. Issue #25 tracks that scope.
PR #29 added the fixed application schema and tracked migration command.
Runner isolation is tracked separately in issue #30; the owner's revised M6
direction is the [single-user local appliance](local-first.md).

## Implemented local acceptance scope

| Area | Implemented behavior and evidence |
|---|---|
| Durable orchestration | transactional claims; leases/fencing; owner and canonical-repository exclusion; default global concurrency two; state/audit writes atomic |
| Recovery/cancel | durable intent; explicit runtime stop confirmation; idle cancellation; expired unknown runtime quarantined with fence increment and slot retained |
| Workflow | persisted fixture plan/test approvals; frozen files + argv + toolchain digest; actual base regression, candidate test/race/vet, scope and read-only review gates |
| Repair policy | at most two repairs; frozen checks re-run; repeated finding/unchanged candidate stops; high/critical findings block |
| GitHub intake | signed issue event, exact repository/actor/label, durable delivery and logical-event dedup |
| Publisher | explicit owner authorization, durable operation, immutable base/candidate, exact branch/head, draft PR reconciliation after missing response |
| Team access | digest-only expiring/revocable tokens; lead/developer/viewer; scoped status/evidence/artifacts; owner-only approval/cancel/publish |
| Administration | trusted bootstrap and member enrollment; membership/quota administration; versioned system/project settings; notification preference storage |
| Quota/usage | reserve with dispatch transaction; settlement with completion; deduplicated ledger; distinct-key budget race; no execution on exhaustion |
| Invalidation | changed policy, membership or PR head stops dependent automation; old evidence cannot authorize a new candidate |
| Operations | database Compose example, health/readiness, CI workflow, repeatable integration script and review runbook |

The executable supported profile is **the deterministic synthetic fixture**.
This establishes local team controls and the full publication path through M5;
it does not establish a general autonomous coding service. Owner acceptance
of PR #24 applies to this local fixture scope.

## Observed checks

- `go test ./... -count=1`, `go test -race ./... -count=1`, and
  `go vet ./...`: passed locally with Go 1.27.5.
- `scripts/test-postgres.sh`: eleven opt-in race-enabled cases, all passed on
  the existing PostgreSQL 16.13 container, each using a new synthetic schema.
  Covers intake replay/concurrency, worker lifecycle, confirmed cancellation,
  process-adapter cancellation, stale approvals, orphan recovery, quota races,
  dispatch concurrency, cross-project access, full flow and changed PR head.
- Live authorized GitHub full flow: created draft
  [PR #27](https://github.com/vucongthanh92/go-agent-orchestrator/pull/27)
  on `issue/25/fixture-776080c1-24da-4c6d-8a6d-8ffc0c0fcf87` with exactly
  three synthetic files; replay returned the same PR. An earlier iteration
  created [draft #26](https://github.com/vucongthanh92/go-agent-orchestrator/pull/26).
  Neither was merged. Later policy-invalidation assertions intentionally stop
  those test runs after publication, preserving historical evidence.
- Real API entry point: `/healthz` and `/readyz` returned 200; authenticated
  `/usage` returned limit 3, used 3, reserved 0. API then stopped.
- All migrations applied, rolled back in descending order, and re-applied
  successfully in a new empty `m5_migrations_check_20261225` schema.
- Process-group cancellation was exercised repeatedly under race detection.
  Stop remains unconfirmed on permission/inspection errors; independently
  observed zombie-only groups cannot execute or write.
- CI targets PostgreSQL 19.0 and runs the same Go and database checks. Its
  observed result is attached to PR #24; local PostgreSQL 16 results alone
  must not be described as PostgreSQL 19 validation.

## Explicit limits and follow-up boundary

- Arbitrary repository/model-generated code is not enabled. Fixture code and
  commands are built-in, trusted and network-independent. Temporary directories
  and process groups are not a hostile-code sandbox. CPU/memory/pid/egress
  containment and a general live multi-session role runtime remain separate
  engineering work before enabling untrusted coding jobs.
- The OpenCode adapter and live cancellation opt-in remain available separately.
  The team full flow does not invoke Codex or Gemini and proves no live model
  coding quality. Named live profiles do not grant execution or publication rights.
- Quota units are fixture dispatch units, not monetary usage. Model token/cost
  billing is not measured by this fixture. Unknown runtime usage keeps its
  reservation pending operator reconciliation.
- Opaque credentials are issued by trusted local administration. OIDC, hosted
  onboarding, credential delivery and transport security are not deployed.
- Notifications are preferences plus persisted/terminal stop reports; no
  email/Slack delivery service. Publication state reconciliation is command
  driven, not a background webhook listener for PR events.
- `main` currently has no branch protection and no rulesets (verified via
  GitHub API). No settings were changed. Draft publication was explicitly
  authorized for this test; human review, required checks and merge policy
  remain the owner's responsibility.
- M6 cloud deployment, backups/restore, load/cost validation and a UI are not
  part of this PR. No deployment or automatic merge was performed.

See [the runbook](full-flow.md) for exact entry points, payloads, validation
commands and safe handling of synthetic test data and credentials.
