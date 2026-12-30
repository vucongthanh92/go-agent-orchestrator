# Go Agent Orchestrator — Local Single-User v1.0 Release Plan

**Repository:** [vucongthanh92/go-agent-orchestrator](https://github.com/vucongthanh92/go-agent-orchestrator)  
**Date:** 2026-12-28  
**Intended repository path:** `docs/local-single-user-v1-plan.md`  
**Status:** owner-approved product direction; implementation and release gates below remain to be completed.  
**Baseline:** main [55392b7](https://github.com/vucongthanh92/go-agent-orchestrator/commit/55392b758203076b2cbdcd88b7a110dfc714927ffdb236bf11d1a21a1cbe955e). Reconcile against current main before starting any phase.

## 1. Release objective and scope

Deliver a usable local product for **one human owner on one Mac (Apple Silicon first)**, managing multiple organizations and projects. The owner installs Docker Desktop, starts the application with Docker Compose, completes first-time configuration, and operates the full software-development workflow primarily from the web UI.

The release is complete when a real Go repository's issue can become a verified draft pull request with explicit human decisions, and the application survives restart/upgrade/restore without losing its records or replaying ambiguous work. It must not require separate host installations of PostgreSQL, Go, Node.js, Git or all AI CLIs for the default Docker-only path.

### Required product capabilities

| Area | v1 scope |
| --- | --- |
| Identity & workspace | One owner, GitHub login, secure first-owner setup/recovery, multi-org/project create/select/rename/archive/restore |
| Repository & tasks | Explicit public/private GitHub repository binding and target branch; manual tasks; GitHub Issues and Jira Cloud task sources; Inbox, explicit conversion, sync/backfill |
| Providers | Model/runtime registration, version and authentication preflight, enable approved profiles, assign providers/models per task and role |
| Workflow | Plan, plan approval, test authoring, frozen acceptance approval, developer, independent verification, independent review, publish approval, draft PR |
| Daily UI | Real task/run list, project selector, status, timeline, proposal, tests, candidate diff, evidence, approval, cancel, human retry/reassignment, quota/usage, PR link/status, failure notifications in app |
| Operations | One persistent local application container, disposable job containers, tracked migrations, upgrade, restart/reconciliation, tested backup & restore, clear setup guide |

**Out of scope:** managed cloud, public management UI, team invitations/member switching, arbitrary language support (Go repositories first), other identity providers, GitLab publishing, Jira Data Center/OAuth webhook support beyond the agreed Jira Cloud admin contract, Slack/email notification delivery, Kafka, Redis, K8s, automatic merge, and arbitrary third-party plugins. No auto-execution on receiving a ticket.

## 2. Verified starting point

Do not rebuild existing capabilities. Read `AGENTS.md`, `README.md`, `docs/implementation-plan.md`, `docs/local-first.md`, `docs/assigned-worker.md`, `docs/public-webhooks.md`, `docs/github-login.md` and `docs/web/` first. Check current code, open issues, merged PRs and actual CI; old roadmap checkboxes are not authoritative.

| Capability | Confirmed baseline | Remaining |
| --- | --- | --- |
| Durable orchestration | PostgreSQL/GORM, migrations, leases/fencing, RBAC, quota reservation/settlement, audit and approval gates ([#24](https://github.com/vucongthanh92/go-agent-orchestrator/pull/24), [#29](https://github.com/vucongthanh92/go-agent-orchestrator/pull/29)) | Reliable integration and recovery; real usable UI |
| Runtime and verification | Isolated RunnerManager and native OpenCode synthetic flow with separate Codex/Gemini sessions; real independent Docker tests ([#32](https://github.com/vucongthanh92/go-agent-orchestrator/pull/32), [#33](https://github.com/vucongthanh92/go-agent-orchestrator/pull/33)) | General-purpose Go repo work; repeatable confirmed stop |
| Provider routing | Assigned roles per task, offline Claude/Codex/legacy Gemini adapters, small successful native Claude probe ([#43](https://github.com/vucongthanh92/go-agent-orchestrator/pull/43)) | Native Codex no-tools contract; Linux runtime/auth; Antigravity adapter; online Developer path; native acceptance for each enabled provider |
| Issue intake & PR | Signed GitHub/Jira Inbox, real GitHub forwarding smoke, explicitly accepted revision becomes one task; separate Go publisher and real offline fixture draft PRs ([#47](https://github.com/vucongthanh92/go-agent-orchestrator/pull/47), #24); live-model publication in tests mocked | Pull sync/backfill, source configuration UI, Jira live acceptance, general-repo publisher, PR reconciliation |
| Workspace & UI | GitHub sign-in, real organization/project/public repo setup, Inbox, Workspace Management, versioned org/project rename merged ([#49](https://github.com/vucongthanh92/go-agent-orchestrator/pull/49), [#51](https://github.com/vucongthanh92/go-agent-orchestrator/pull/51), [#53](https://github.com/vucongthanh92/go-agent-orchestrator/pull/53)); other screens are explicitly previews | Archive/restore (#52 phase B), private repo access, actual run/approval/usage UI, source/provider setup |
| Deployment | PostgreSQL-only development Compose; Go worker/API and verifier images are available | Complete persistent local appliance, clean Mac acceptance, backup/recovery/upgrade |

Latest baseline main CI [run 52222003560](https://github.com/vucongthanh92/go-agent-orchestrator/actions/runs/52222003560) succeeded. An earlier main run [52219100050](https://github.com/vucongthanh92/go-agent-orchestrator/actions/runs/52219100050) failed at `TestChangedPRHeadInvalidatesEvidence` (SASL auth / context canceled during dispatch). This is evidence of a failure, not a diagnosis. Open [#35](https://github.com/vucongthanh92/go-agent-orchestrator/issues/35) stop-proof, [#42](https://github.com/vucongthanh92/go-agent-orchestrator/issues/42) quota-tail and [#45](https://github.com/vucongthanh92/go-agent-orchestrator/issues/45) CLI fixture deadlines remain tracked until tested fixes establish closure. A green rerun alone does not fix intermittent failures.

## 3. Target architecture

Preserve one Go module and existing modular monolith, PostgreSQL schema and React/TypeScript frontend with embedded production assets.

```mermaid
flowchart TD
    Browser["Owner browser (127.0.0.1:8080)"] --> API
    Source["GitHub Issues / Jira Cloud"] --> Edge["Optional HTTPS webhook-only edge"]
    Edge --> Receiver
    subgraph App["Single persistent application container"]
      API["Go API + embedded React UI"]
      Worker["Go worker / policy / orchestration"]
      Receiver["Separate webhook receiver"]
      DB[("Private PostgreSQL")]
      API <--> DB
      Worker <--> DB
      Receiver --> DB
      API --> Publisher["Trusted publisher"]
      Worker --> Manager["Trusted RunnerManager"]
    end
    Volume[("Persistent private volume")] --- App
    Manager --> Runtime["On-demand verified AI runtime image"]
    Manager --> Dev["Disposable Developer sandbox"]
    Manager --> Verify["Independent disposable Test Executor"]
    Runtime --> Provider["Approved external AI service"]
    Publisher --> PR["GitHub draft PR"]
    PR --> Browser
```

- **Application container:** build pinned Go binaries and React static assets using multi-stage images. Run PostgreSQL, migrations, API, worker and optional webhook receiver under a supervisor. Wait for DB readiness before claims; on shutdown stop new claims, cancel/reconcile active operations, persist stop evidence, then stop DB. If any runtime stop is uncertain, quarantine durably. Do not reset data automatically.
- **Networking:** bind internal services appropriately for Docker publishing; bind management port on the host to `127.0.0.1` only. Keep PostgreSQL private. Webhook receives only on its separate explicitly enabled ingress; never expose management routes or Docker control to public traffic. No privileged Docker-in-Docker.
- **Storage:** separate private paths/volumes for PostgreSQL, configuration/encrypted credentials, key material, runner journals, artifact store. Document retention, backups and restore. Never expose credentials/raw secret paths in logs/UI.
- **Runner authority:** only the trusted manager controls Docker; Docker socket access is powerful and must not reach untrusted Developer/Test containers or public APIs. Bound CPU/RAM/PIDs/time/output/filesystem/network; verify actual stop and retain quarantine. Use digest-pinned images. No unrestricted host HOME or local repository mounts.
- **Repository & credentials:** trusted checkout resolves approved immutable base SHA and exports a bounded workspace. Developer receives only the approved workspace and necessary constrained model access; independent verifier has no provider, GitHub, DB credentials or Docker socket. A narrowly scoped credential proxy/runtime boundary is a prerequisite for online Developer, not solved by handing secrets to a sandbox.

## 4. AI provider policy (owner-confirmed)

**Integration and verification priority, in exact order:**

1. **Codex CLI**
2. **Claude Code**
3. **Gemini via Antigravity CLI (`agy`)** — separate adapter; legacy Gemini CLI no longer serves the owner's use case. Do not relabel the legacy Gemini decoder/fixtures as Antigravity support.
4. **OpenCode**

Retain existing OpenCode functionality, but it is fourth priority for new integration work. This is **not** an automatic fallback chain.

### Docker-only default and optional host-native mode

The default release bundles or retrieves pinned Linux-compatible **AI runtime images** on demand for the selected provider. These are separate from the persistent application image, independently versioned and updated. Only CLI/agent runtime code is installed locally; models are hosted by their providers. The user authorizes the selected provider account or API key through a supported, verified setup. Do not require every provider or all host CLIs. Never bake account secrets into images.

Linux runtime authentication does not automatically inherit macOS Keychain or a host CLI login. Verify supported provider auth in a clean ARM64 Docker environment; if a specific provider cannot safely authenticate or meet the role contract, show it as unsupported/disabled with a clear reason. An optional authenticated host runtime bridge may later reuse locally installed/logged-in CLIs; it must be explicitly enabled, scoped, have verified teardown, and never become a silent requirement for Docker-only acceptance. Do not mount the entire host HOME/Keychain.

### Immutable per-task role assignment

The owner chooses the provider, model, effort (where supported) and policy for Planner, Test Author, Developer and Reviewer, optionally Publication Author. Preserve the existing permission hierarchy, provider/version/image/command bindings and digests. Require independent reviewer/test gates; prefer a distinct provider or model for review of a developer's patch. Test Executor is deterministic Docker; Publisher is trusted Go, not AI. A model may draft text but cannot approve or publish.

### Explicit human-controlled provider switching

**AI quota/token exhaustion or provider-reported errors MUST NOT automatically transfer the task to another AI or silently retry another profile.** Persist the failure, billable usage if known, operation IDs and stop status; pause at the existing appropriate human-intervention state (normally `NEEDS_HUMAN`). In UI offer explicit human decision: retry same provider, reassign provider/model, or cancel. A human must execute the decision.

- Require confirmed termination/reconciliation of previous operation before another attempt. If stop is unknown, hold lease/reservation/quarantine until proven safe; no new run to bypass it.
- Reassignment creates an immutable new assignment/configuration snapshot and auditable attempt; invalidate affected progress/approval/evidence and require reapproval before further model effects. Retain history and avoid double settlement.
- No automatic cross-provider substitution even on preflight failure. Report unavailable provider and let owner select another.
- Existing bounded verification-driven repair policy is distinct from model error/fallback and may continue only within approved limits and frozen checks. Never retry ambiguous submission, cancel, or publication.
- Expose known tokens, calls and costs separately from internal dispatch allowances. Unknown usage is unknown, never zero. Enforce configured call, duration, concurrency and quota limits; avoid promising precise subscription balance or dollar caps without provider evidence.

For each enabled adapter: verify the exact native version, authentication, supported model/flags, structured output/schema, role/tool restrictions, malformed/partial output, bounded resources, timeout, actual stop/descendants, no post-stop effects, and restart reconciliation. Use offline fixtures first. Real model calls need explicit owner approval, narrow test scope and limits.

## 5. Implementation roadmap and acceptance gates

Estimated planning effort: **17–26 focused working days** (L0 2–3, L1 2–4, L2 3–4, L3 5–7, L4 3–5, L5 2–3). Estimates are not deadlines; provider isolation and real-repository acceptance are the largest uncertainty. Implement reviewable issue/PR slices, preserving existing behavior. Shorten or split phases based on observed code, not by weakening gates.

| Phase | Target / dependencies | Required deliverables and acceptance |
| --- | --- | --- |
| **L0 — Stabilize** | Starts now; existing issues #35/#42/#45 and known CI failure | Reproduce and resolve stop-proof, queue/quota, fixture deadline and DB-context issues; preserve all assertions. Required unit/race/vet/PG/Docker/web CI green on repeated runs, including cancellation/observer failure. Verify no orphan processes, no lost quotas. If reproducer fails, report uncertainty rather than claim fix. |
| **L1 — Local appliance** | L0 stability; packaging may be developed in parallel on isolated branch | Build Linux ARM64 multi-stage appliance + Compose release, supervisor, DB readiness/migration, one loopback management port, optional webhook-only port, durable volume, health/readiness and clean shutdown. Create from a clean Docker Desktop install, restart, recover records, and replay safe migrations. Existing developer Compose remains available; publish release-specific config without resetting user DB. |
| **L2 — Workspace & connections** | L0, L1 entry point | Reuse working GitHub OAuth, org/project create/select/rename; implement #52 safe archive/restore (no destructive cascade; reject active/ambiguous/quarantined work). Add verified public/private repo read and separately scoped publish connections; UI for GitHub Issues/Jira source and connection health. Manual task, pull/manual/periodic catch-up sync with durable cursor, signed webhook optional. Ensure retries/dedup, stale/equal-time conflicts, closed/deleted item handling and no automatic run. Prove two orgs/projects, immutable repo IDs, project isolation, one accepted source revision → one task. |
| **L3 — Real repository workflow** | L0; L2 trusted task/repository binding; runnable images from L1 | Replace fixture-only checkout/candidate/publisher with bounded real Go repo flow. Pin immutable base SHA; approve scope, allowed changes, test commands and acceptance bundle before Developer. Build least-privilege online model access, independently run frozen regression on base/candidate, test/race/vet as applicable, review read-only, bounded repair, validate candidate digest and publish approval. Verify Codex → Claude → Antigravity → OpenCode in that priority, enabling only verified adapters. User can manually switch providers after safe stop. Prove an approved issue on a disposable real Go repo creates a real draft PR; different reviewer and deterministic checks, issue link and evidence, no model-held publish credential. |
| **L4 — Complete Web UI** | L2/L3 stable contracts; iterate incrementally | Keep warm editorial UI. Replace runtime mock data for task detail, plan/test/publish approval, provider setup/version/probe, role selection, run timeline, events/evidence, diff, cancellation/stopped/quarantined state, human retry/reassignment, quota/known usage, draft PR link/status. Real server-side authorization, CSRF/Origin, expected versions/digests; reject stale approvals. Synthetic demo clearly separate. Desktop/mobile browser tests show complete flow via UI without curl/go run. |
| **L5 — Release acceptance** | All earlier gates passed | Supply tagged/pinned release assets, README setup/troubleshooting, resource and credential diagnostics, backup/restore/update commands, storage retention. Clean Apple Silicon Mac test with only Docker Desktop + browser, owner-approved provider login and disposable repo. Restart app mid-run; reconcile without duplicate work; restore backup into a separate install and verify records. Report exact versions, main SHA, CI/release evidence and known limits. |

### L3 sequencing detail

The proposed slices, contracts and owner decisions are in the
[L3 real repository workflow plan](l3-real-repository-workflow.md).

1. Define target real-repository contract: Go project with validated test/build commands, finite allowlisted workspace, immutable base/ref, dependency strategy (prebuild/download in a trusted controlled step, verifier offline), no private production secrets.
2. Codex first: solve the current native role/tool contract safely; test offline and then approved native. For Developer integrate a least-privilege model channel with bounded code-writing tools. No native activation until contract passes.
3. Claude next: reuse existing restricted/no-tools native evidence but revalidate Linux/container auth + cancellation. Gemini/Antigravity next: implement separate protocol from documented current CLI, test structured outputs and real stop; do not assume CLI EOF means cancellation. OpenCode last: preserve pinned existing adapter and revalidate in the target release.
4. Generalize the trusted publisher, enforce exact branch/base/head, approved digest, idempotency/reconciliation and human publication approval. Do not grant model direct network/publisher authority.
5. If any provider remains unsupported, stop at that acceptance gate, show its status and ask the owner whether release scope can be narrowed. A release cannot claim all four are supported unless each passes native acceptance. Do not allow any provider to be enabled without verified capabilities.

## 6. Installation and configuration (target release)

The following is the **planned release UX**, not a claim that these commands exist on current main. Package a release Compose file plus versioned images/runbook so the owner can run:

```sh
# In the downloaded release directory, using the release-provided compose.yaml
docker compose up -d
# Open http://127.0.0.1:8080
docker compose ps
docker compose logs -f
# Graceful shutdown; preserve persistent volumes
docker compose stop
```

Never instruct a normal user to use `docker compose down -v` to upgrade or troubleshoot. Refuse migration checksum mismatch; protect keys and backup before upgrades. Document supported Mac Docker Desktop resources after measuring realistic workload; do not invent performance guarantees.

| Dependency / setup | Required? | Who configures it and where? |
| --- | --- | --- |
| Docker Desktop, with Compose | Yes | User installs on Mac; validate engine/ARM64 and manager access at startup |
| Browser | Yes | User opens loopback UI |
| Go, PostgreSQL, React build, Git, supporting tools | Bundled in appropriate image | Build/release automation; no host SDK or database required |
| Owner setup | Yes | One-time installation credential protected first-owner claim; securely provision key material, recovery guidance; no duplicate workspace |
| GitHub OAuth App | Yes for GitHub sign-in | User registers dedicated app, configures private client ID/secret; use existing fixed callback `http://127.0.0.1:8080/v1/ui/auth/github/callback`. Keep OAuth identity distinct from read/publish rights. |
| Repository read/write grants | For real repository work | Owner grants selected project/repo read/checkout and separate bounded publish authority, only necessary rights. Respect org approval/private repo constraints; verify consent and expiry. Credential encrypted/private server-side; no secrets in browser storage or runtime logs. |
| AI access | At least selected role providers | Download/enable corresponding runtime image, preflight, user login or API key through supported method; no auto-billing or credential copying. Show unavailable/expired and known limitations. |
| Source credentials | For issue import | Owner connects GitHub Issues/Jira Cloud with minimal read rights; choose repo/project/JQL. Manual task does not require source grant. |
| Webhook | Optional for push | Configure provider + per-source secret and explicitly chosen HTTPS tunnel/edge to receiver only. Pull sync default makes local deployment useful without public endpoint and reconciles missed events after restart. GitHub CLI forward remains development-only. |
| Host AI CLIs | Optional host-bridge mode only | Install/login selected provider on Mac, start scoped bridge only when implemented and verified; Docker-only path must not need it. |
| Cloud, Redis, Kafka, Kubernetes | No | Out of v1 scope. |

## 7. End-to-end Definition of Done

Use a clean isolated release install, not the owner's live database or production repository. Approve live access and model spend explicitly. Record artifact digests, observed commands/results, actual CI, failure reasons and cleanup. At minimum:

- [ ] A clean Mac starts with Docker Desktop and release Compose only, no host language toolchain/DB/CLI required for the default path; loopback UI and readiness work.
- [ ] First owner can log in and manage two separate organizations/projects, link authorized public/private repo, rename and safely archive/restore; no cross-project credential use.
- [ ] GitHub Issue and supported Jira Cloud source enter Inbox via configured sync; signed push tested when enabled. Duplicate, stale/ambiguous and missed deliveries never duplicate tasks. Manual task also works.
- [ ] UI allows role assignments only to enabled verified profiles; persisted model/role/version policy is inspectable. Native provider test evidence corresponds to claimed support.
- [ ] A real Go issue is planned and accepted by owner; same frozen regression digest fails for the intended reason on pinned base and passes on candidate; independent checks and read-only review pass, scope respected. A rejected plan/test/review, changed candidate, or forged success cannot publish.
- [ ] Explicit owner approves actual verified candidate, Go Publisher creates exactly one draft PR in the approved non-production repo, records source issue URL, evidence and PR; never merges automatically.
- [ ] Exhausted quota, provider error, deadline and cancel leave actionable state. User manually changes provider after stop confirmation; unknown stop is quarantined, approvals cannot be reused inappropriately, no duplicate run/publication/usage settlement. Test lost response, late result, worker/container restart.
- [ ] User completes the flow, reads logs/evidence/diff/usage, approves or cancels, from real UI (not preview). Display unknown provider usage honestly.
- [ ] Stop/restart preserves task/run/settings/approval/credential data; recovery does not blindly resume. A backup is restored to an isolated test installation and data verified. Versioned migration and upgrade verified; test resources cleaned.
- [ ] Full required checks pass on the actual release SHA: Go unit/race/vet, PostgreSQL integration, runner isolation and cancellation, browser desktop/mobile, and opt-in owner-authorized real provider/source/repo smoke tests. CI intermittency is documented and resolved or explicitly scoped/approved by owner; no skipped or relaxed safety tests.

## 8. Implementation protocol for Codex

- Follow repository `AGENTS.md` and issue-first workflow. Use issue-specific branches `issue/{id}/{name}`; link PR to the relevant issue. Update relevant documentation with observed status and precise acceptance evidence.
- Do not mark a task complete only because code was merged or a mock test succeeded. Record implemented vs live verified vs offline-only vs blocked separately.
- Re-read main HEAD, latest merged PRs, current CI and open issues before each phase. Preserve already implemented rename/Inbox/worker/approval functionality. Reuse existing packages, config and migrations instead of rewriting.
- Start with L0 then request review at each scoped milestone. No broad multi-phase rewrite in one PR. Do not weaken safety checks or run against owner data; use disposable test schemas/repos and explicitly authorized native probes. No push/PR publication/merge/deployment without owner authorization under existing repo policy.

### Copy-paste kickoff prompt

```text
Read AGENTS.md, README.md, docs/local-single-user-v1-plan.md and all referenced
architecture, local-first, workflow, security and provider documentation.
Inspect current main, merged and open PRs/issues, release gaps and CI.
The immediate product goal is Local Single-User v1.0 on Docker Desktop (Apple
Silicon first), with one persistent application container, separate on-demand
AI runtime images and isolated Developer/Test containers.

Owner decisions: provider integration priority is Codex > Claude Code >
Gemini via Antigravity CLI > OpenCode. Per-task/per-role assignments are
explicit; no automatic fallback or provider switching on model errors/quota
exhaustion. Human chooses and executes retry/reassignment/cancel after
confirmed stop, with fresh binding and applicable approvals. Preserve existing
quarantine, evidence and publisher protections. Docker-only default; host
runtime bridge optional, not required.

Begin with L0 ONLY. Produce a concise gap/issue mapping against current main;
identify which existing issues to reuse. Reproduce the tracked stop-proof,
quota-tail, deadline and PostgreSQL failure paths as applicable, implement one
small reviewed fix at a time, and keep assertions intact. Run appropriate
offline/unit/race/vet/PG/Docker/web checks and report exact outcomes. Do not
perform paid/live model calls, deploy, change account settings, operate on
production data, or publish/push/merge without separate owner authorization.
Stop for owner review after the scoped slice; advance phases only when their
acceptance conditions are met. Report blocked/unknown cases explicitly.
```

## References (contracts to reverify at implementation)

- [Current repository](https://github.com/vucongthanh92/go-agent-orchestrator) and [local-first design](https://github.com/vucongthanh92/go-agent-orchestrator/blob/main/docs/local-first.md)
- [Docker Desktop networking](https://docs.docker.com/desktop/features/networking/), [Docker engine security](https://docs.docker.com/engine/security/), [volumes](https://docs.docker.com/engine/storage/volumes/)
- [Antigravity authentication](https://antigravity.google/docs/install/?tab=cli), [headless contract](https://antigravity.google/docs/cli/headless/)
- [GitHub webhooks](https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks), [fine-grained token permissions](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)
- [Jira Cloud webhooks](https://developer.atlassian.com/cloud/jira/platform/webhooks/)
