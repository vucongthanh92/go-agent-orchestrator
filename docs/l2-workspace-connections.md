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
human approval and verified evidence is L3 work. GitHub/Jira source sync
remains in L2.

See the GitHub documentation for [installation token scope](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app) and [pull request permissions](https://docs.github.com/en/rest/pulls/pulls#create-a-pull-request).

Plans and milestones are tracked in the [GitHub Wiki](https://github.com/vucongthanh92/go-agent-orchestrator/wiki).
