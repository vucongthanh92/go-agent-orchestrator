# Local appliance user guide

The L1 appliance runs the Go API, embedded Web UI, worker and private
PostgreSQL together on Docker Desktop for Apple Silicon. You can sign in
with GitHub, manage organizations and projects, and link a public GitHub
repository. The worker runs in `handoff-only` mode and sends claimed runs to
`NEEDS_HUMAN` for manual handling.

## How it fits together

```mermaid
flowchart LR
    Browser["Browser at 127.0.0.1:8080"]
    GitHub["GitHub OAuth"]
    Env["Private .env on the Mac"]
    Compose["Docker Compose"]
    subgraph Appliance["ARM64 appliance container"]
        Supervisor["Supervisor"]
        API["Go API and embedded Web UI"]
        Worker["Handoff-only worker"]
        DB["Private PostgreSQL"]
        Supervisor --> DB
        Supervisor --> API
        Supervisor --> Worker
        API <-->|Unix socket| DB
        Worker <-->|Unix socket| DB
    end
    Data[("appliance-data")]
    State[("appliance-state")]
    Env --> Compose --> Supervisor
    Browser -->|Loopback HTTP| API
    Browser <-->|Consent and callback| GitHub
    API -->|Token exchange| GitHub
    DB --> Data
    API -->|Vault key| State
    Worker -->|Journal path| State
```

## 1. Configure GitHub sign-in

Start Docker Desktop and open a terminal at the root of your checkout. Port
8080 must be available on your Mac. Create or reuse a dedicated OAuth App
for this appliance. Set these values in the
[GitHub OAuth App settings](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/creating-an-oauth-app).

| Setting | Value |
| --- | --- |
| Homepage URL | `http://127.0.0.1:8080` |
| Authorization callback URL | `http://127.0.0.1:8080/v1/ui/auth/github/callback` |

Create the local configuration once:

```sh
(umask 077; cp -n .env.example .env)
chmod 600 .env
```

Edit `.env` and fill in `GAO_GITHUB_CLIENT_ID` and
`GAO_GITHUB_CLIENT_SECRET`. The `.env` file is Git-ignored. Keep it private
and avoid sharing resolved Compose configuration or container inspection output,
which can contain the secret.

## 2. Start the appliance

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml up -d --build --wait
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/v1/ui/auth/github
```

The first build downloads the pinned build inputs. On startup the supervisor
waits for PostgreSQL, applies pending migrations, then starts the API and
worker. A ready probe returns HTTP 200 with an empty body. The OAuth probe
reports `"configured":true` when configuration is loaded.

## 3. Claim the installation and use Workspace

If the OAuth probe reports `"setup_required":true` on a fresh installation,
create a first-owner code:

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml exec -u postgres appliance \
  env 'DATABASE_URL=postgresql://postgres@/postgres?host=/run/postgresql&sslmode=disable' \
  /opt/gao/bin/owner-setup
```

Open [Sign in](http://127.0.0.1:8080/login) using **127.0.0.1**. Enter the
one-use code within 10 minutes and approve access on GitHub. GitHub returns
your browser to the local callback and the appliance opens the Workspace.
For subsequent logins, use the same GitHub account. If the database already
contains users and the appliance has no owner, review the existing user UUID
and add `--existing-user <uuid>` after `/opt/gao/bin/owner-setup`. See the
[explicit linking procedure](github-login.md#run-and-claim-the-installation).

```mermaid
sequenceDiagram
    actor Owner
    participant UI as Local appliance
    participant GH as GitHub
    Owner->>UI: Start Compose and check readiness
    Owner->>UI: Issue and enter a setup code on first use
    UI-->>Owner: Authorization URL
    Owner->>GH: Sign in and grant consent
    GH-->>Owner: Redirect browser to loopback callback
    Owner->>UI: Return to the callback
    UI->>GH: Exchange code
    UI-->>Owner: Open Workspace as owner
```

In Workspace, create or select an organization, create a project, then link a
public GitHub repository. Repository linking and issue delivery are separate
steps. If you have configured a signed issue source, the Inbox lets you review
incoming issues and explicitly create tasks.
See the [Inbox guide](web/inbox.md) and [workspace lifecycle guide](workspace-archive-restore.md).

## 4. Stop, restart and update

Use the same checkout or Compose project name on subsequent starts so Docker
finds both existing named volumes. To stop the appliance:

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml stop
```

Run the `up -d --build --wait` command again after pulling an update or editing
`.env`. Compose applies changed environment variables when it recreates the
container. A plain restart uses the existing container environment.

| Named volume | Contents |
| --- | --- |
| `appliance-data` | PostgreSQL data, including owner, projects and migration ledger |
| `appliance-state` | Private configuration, credential key and journal files |

Keep the two volumes together. The PostgreSQL volume is paired with its
credential key. Restore the matching state volume if the key is lost.
Reserve `down --volumes` for intentionally deleting a disposable installation.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Build succeeds but startup fails to bind port 8080 | Check which local process or container is already using the port. The OAuth callback is fixed to port 8080. |
| OAuth probe reports HTTP 404 | Confirm both credentials are in `.env` and run `up` again to recreate the service. If both are blank, an existing volume config can still supply OAuth settings. |
| Setup code expired or rejected | Issue a fresh code for an unclaimed installation. If already claimed, sign in with the linked GitHub account. |
| Callback is rejected | Compare the GitHub callback character for character and use the same `127.0.0.1` browser origin throughout. |
| Missing or mismatched key | Check the Compose project name and restore the state volume paired with the database. |
| Migration checksum error | Check that the image matches the intended checkout and follow the [migration guide](database.md). |
| A claimed run is `NEEDS_HUMAN` | Review it manually. This is the appliance's handoff-only worker behavior. |

For startup logs, run:

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml logs --tail 100 appliance
```

For implementation details, smoke tests and the deployment contract, see the
[L1 appliance reference](l1-appliance.md).
