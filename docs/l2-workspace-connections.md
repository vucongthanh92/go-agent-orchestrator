# L2 workspace and connections

Start with the L1 appliance and existing Workspace Management. Issue #78 adds
the owner API for creating a manual task scoped to a project. It reuses the
existing task and run transaction.

`POST /v1/ui/workspace/projects/{project_id}/tasks` accepts a title,
description and a full 40-character GitHub commit SHA. Workspace offers the form
for active, linked projects. The server resolves the immutable repository ID
and verifies reachability from the linked target branch before intake.
See the [GitHub compare API](https://docs.github.com/en/rest/commits/commits#compare-two-commits).

The endpoint requires the authenticated owner session, same-origin request,
CSRF header, idempotency key and current project write permission. An enabled
project and its active policy are required by the underlying intake. Reusing
the same key and payload returns the original receipt. Changing the payload
under the same key returns HTTP 409. The accepted response contains a task ID,
run ID and initial state. The request cannot select a runtime. The appliance
worker continues in handoff-only mode.

General public/private repository reads, scoped publish connections and
GitHub/Jira source synchronization remain L2 work.

Plans and milestones are tracked in the [GitHub Wiki](https://github.com/vucongthanh92/go-agent-orchestrator/wiki).
