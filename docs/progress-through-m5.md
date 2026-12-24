# Combined M2–M5 work

The owner requested that the remaining work through M5 stay in PR #24.
Issue #25 tracks this scope. Keep the PR open until full-flow review.

## Verified additions

- PostgreSQL-backed bearer token digests, expiry and revocation lookup.
- Project membership with project lead, developer and viewer roles.
- Team API mode with project membership checks on intake, status and cancellation.
- Durable plan/test approval with state-version and digest checks.
- Atomic quota reservations with operation-key deduplication.
- Idempotent settlement of abstract usage units.
- GitHub issue webhook signature, actor, repository and trigger validation.

PostgreSQL 16.13 integration checks cover concurrent reservation deduplication,
quota exhaustion, repeated settlement, unauthorized HTTP access, viewer writes,
and durable approval with stale-version rejection.

## Outstanding acceptance gates

- Complete the persisted planner/test-author/developer/reviewer workflow,
  recovery and bounded repair paths.
- Wire quota reservations and usage settlement into every worker dispatch.
- Complete membership/settings administration and notification preferences.
- Invalidate approvals when policy settings change.
- Persist webhook deduplication and reconcile authorized draft publication.
- Exercise a full API-to-verified-draft-PR flow and two-user/two-project flow.
- Verify isolated execution and fail closed for unknown termination.

M5 is pending until these gates are implemented and verified.
