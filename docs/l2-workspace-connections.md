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

## Read access for private repositories (#82)

Public repository onboarding still works with the owner’s existing GitHub OAuth
login. To connect a private repository or explicitly scope read access to a
public repository, use a separate GitHub App. Configure **Contents: Read-only**
and the required **Metadata: Read-only** permission. Install the app on
selected repositories. Keep this app independent of any future publish app.

1. Start the appliance with working owner sign-in. From outside the repository,
   obtain the GitHub App PEM and copy it into the appliance state volume:

   ```sh
   docker compose --env-file .env -f deployments/appliance.compose.yaml exec -T -u postgres appliance \
     sh -c 'umask 077; set -C; cat > /var/lib/gao/config/github-read-app.pem' < "$READ_APP_PEM_PATH"
   ```

2. Set `GAO_GITHUB_READ_APP_CLIENT_ID` in `.env` to the GitHub App's client
   ID and recreate the appliance using the [same Compose project](l1-appliance.md).
   For a standalone API, set `GAO_GITHUB_READ_APP_KEY_FILE` to an owner-only PEM
   file.
3. In Workspace, choose an unlinked project, select **Use a configured GitHub
   read app**, and enter the numeric repository and installation IDs. Confirm
   the link. Then create a manual task using a commit on the linked target branch.

The API mints a short-lived token for the stored installation and repository
ID on demand, verifies its repository scope, and rejects extra or write
permissions. The browser supplies IDs only. The project binding stores no
token, and verified reads never supply publication credentials. An expired or
revoked grant, missing configuration or scope mismatch blocks manual intake.
Remove the repository from the installation or uninstall the read app to
revoke access on GitHub. Existing project bindings remain immutable.

See [GitHub's installation token documentation](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app).
## Verify publish access for a linked project (#84)

Create a dedicated GitHub App with **Contents: Read and write**, **Pull
requests: Read and write**, and the required **Metadata: Read-only** permission.
Install it on the selected repositories. Use a separate GitHub App client ID,
private key and installation from the read connection.

1. Copy the publish App PEM from outside the checkout into the appliance state
   volume. Set `PUBLISH_APP_PEM_PATH` to the downloaded key file before running:

   ```sh
   docker compose --env-file .env -f deployments/appliance.compose.yaml exec -T -u postgres appliance \
     sh -c 'umask 077; set -C; cat > /var/lib/gao/config/github-publish-app.pem' < "$PUBLISH_APP_PEM_PATH"
   ```

2. Set `GAO_GITHUB_PUBLISH_APP_CLIENT_ID` in `.env` and recreate the appliance
   using the same Compose project. A standalone API also needs
   `GAO_GITHUB_PUBLISH_APP_KEY_FILE` set to a private PEM file.
3. Select an active, linked project in Workspace. Under **GitHub publish grant**,
   enter the publish App installation ID, confirm the selected repository and
   choose **Verify and save grant**.

Verification requests a short-lived installation token for the linked
repository ID and checks the returned permissions and repository scope. The
project stores the verified installation reference and timestamp. The browser
receives configuration status, and tokens stay inside the verifier. A saved
grant records a successful verification at enrollment. Verify again to check
current access, or remove access in GitHub to revoke the grant at its source.

Grant enrollment leaves run state and approvals untouched. The appliance
worker remains in handoff-only mode. Live publication with a fresh grant,
human approval and verified evidence is L3 work.

See the GitHub documentation for [installation token scope](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app) and [pull request permissions](https://docs.github.com/en/rest/pulls/pulls#create-a-pull-request).

## Task source connections (#86)

Select an active linked project in Workspace and open **Task sources**.
A connection records its project, provider identity, last check time and
result. **Verified** means the last read probe succeeded. **Recheck** evaluates
the saved target again and records **Unavailable** if it can no longer be
verified. An unconfigured source has no successful setup on record.

- **GitHub Issues** uses the immutable repository ID already linked to the
  project. For a public OAuth binding, it uses the existing public read path.
  For a GitHub App binding, enable **Issues: Read-only** on the read App and
  accept the change in the installation. The API checks with a short-lived
  token scoped to Issues read for that repository.
- **Jira Cloud** uses a configured Atlassian Cloud ID and a numeric Jira
  project ID. Use scoped Jira API tokens with read access, such as
  `read:jira-work`, and restrict the associated account to Browse Projects
  and the issue access it needs. The API verifies the project ID and checks
  issue search access through the fixed Atlassian Cloud gateway.

Provision Jira credentials in a private JSON file outside the repository.
Each entry covers one Cloud ID:

```json
[
  {
    "cloud_id": "55555555-5555-4555-8555-555555555555",
    "email": "jira-reader@example.test",
    "token": "replace-with-scoped-token"
  }
]
```

Copy the file into the running appliance's state volume before enabling Jira.
Set `JIRA_CONNECTIONS_PATH` to your local credential file:

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml exec -T -u postgres appliance \
  sh -c 'umask 077; set -C; cat > /var/lib/gao/config/jira-connections.json' < "$JIRA_CONNECTIONS_PATH"
```

Set `GAO_JIRA_CONNECTIONS_ENABLED=true` in `.env` and recreate the appliance
with the same Compose project. For a standalone API, point
`GAO_JIRA_CONNECTIONS_FILE` at the private file. In Workspace, select
**Connect Jira Cloud** with the provisioned Cloud ID and project ID.
See the [Atlassian scoped token guide](https://support.atlassian.com/atlassian-account/docs/manage-api-tokens-for-your-atlassian-account/)
and [Jira project API](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-projects/).

Source connection checks leave webhook registration and ticket import to their
own controls. Existing signed webhook setup and Inbox conversion continue to
use their existing configuration.

## Sync connected sources (#88)

In Workspace, choose **Sync GitHub Issues now** or **Sync Jira Cloud now**
to queue a sweep. To opt a source into a sweep every 15 minutes after the
previous one completes, enable the corresponding periodic sync checkbox.
Workspace shows the queue, checkpoint, completion or retry status and the last
attempt time. Synced issues appear in Inbox. Create tasks explicitly from the
revision you want to accept. The appliance worker stays handoff-only.

- GitHub reads bounded batches in issue-number order up to a ceiling observed
  at the start of the sweep. It skips pull requests and missing numbers.
  Jira uses a project-filtered search and saves the provider continuation
  token. An invalid saved Jira token restarts the sweep safely.
- PostgreSQL commits Inbox revisions together with the cursor. A failure
  leaves the previous checkpoint intact. After an interrupted process,
  another process can resume after the one-minute lease expires. The service
  honors provider retry delays and replays completed revisions idempotently.
- When the project, provider and canonical source target match, sync and
  signed webhooks share the same Inbox identity. Stale updates retain the
  current revision. Equal-time conflicting updates require reconciliation.
  Closed issues are imported with their provider state. Missing or
  inaccessible issues never produce a deletion.
- Sweeps revisit the source to pick up edits. For large GitHub repositories,
  a full sweep can span multiple batches and provider rate limits.

See [GitHub Issues REST endpoints](https://docs.github.com/en/rest/issues/issues)
and [Jira enhanced issue search](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issue-search/).

Plans and milestones are tracked in the [GitHub Wiki](https://github.com/vucongthanh92/go-agent-orchestrator/wiki).
