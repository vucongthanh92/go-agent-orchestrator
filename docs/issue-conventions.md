# Issue conventions

Use one primary type per issue. Titles help scanning; GitHub labels support
filtering. Templates in `.github/ISSUE_TEMPLATE/` prefill both for new issues
once this change is merged to the default branch.

| Type | Title prefix | Existing label | Use |
| --- | --- | --- | --- |
| Plan / documentation | `[Document]` | `documentation` | Roadmap, design, progress/acceptance tracker, runbook |
| Bug / investigation | `[Bug]` | `bug` | Defect, intermittent failure, unresolved symptom |
| Implementation | `[Feature]` | `enhancement` | A bounded feature or improvement |

Examples: `[Document] L1 appliance design`, `[Bug] Worker loses completed-step
result`, `[Feature] Add source sync controls`. A milestone tracker can be a
Document linking individual Feature/Bug issues; one feature need not contain its
whole milestone. Use existing labels; do not introduce overlapping synonyms.

Before code, create/reuse the matching issue and use `issue/{number}/{name}`.
Record scope, acceptance and exact checks. Keep original failures and distinguish
observed behavior, hypothesis, fix, offline verification and live acceptance.
Link a resolving PR with `Closes #N`; use `Refs #N` for a broader tracker that
must remain open. Renaming does not change issue IDs or historical URLs.

Close a fixed bug with regression/base-candidate evidence and merged PR. If the
owner chooses closure after non-reproduction, explicitly say root cause/fix is
unconfirmed, record tested versions/commands and reopen on recurrence. Do not
rewrite a passing rerun or triage closure as a demonstrated production fix.
Preserve required assertions, deadlines, unknown-stop quarantine and approval
rules. Avoid credentials, real private prompts/data and raw provider output.

Initial classification covers current open issues and recent L0 bug records.
Older closed history is retained. General questions may keep the existing
`question` label; do not force them into bug/feature or invent completion claims.
