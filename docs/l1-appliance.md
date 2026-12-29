# L1 local appliance foundation — issue #61

## Baseline and current slice

L0 was accepted after PR #60 merged into main `ad83c7a`. Merge CI
52437845795 and PR CI52435414410 passed both Go/PostgreSQL and Web jobs.
The owner conditionally authorized closing #55 once those gates passed; #55 is
now closed. #59 is merged/closed. #42/#45 remain triage closures with unknown
root causes; reopen on recurrence with original assertions intact.

The L1 target remains one persistent application container on Docker Desktop
(Apple Silicon first): Go API + embedded React, private PostgreSQL, worker and
optional separately routed webhook receiver. Disposable Developer/Test and
selected runtime images remain separate. Docker-only is the default target;
no host CLI login, host HOME mount or automatic provider fallback is assumed.

**Implemented in L1A:** the existing API can explicitly bind the container
interface. This is an entry-point prerequisite, not a complete appliance image,
Compose installation, supervisor or provider integration. The existing database
Compose file stays unchanged. No container/application was deployed.

## API listener contract

`API_LISTEN_ADDRESS` accepts only these values:

| Value | Behavior |
| --- | --- |
| Unset or `127.0.0.1:8080` | Existing host-local default, including development mode |
| `0.0.0.0:8080` | Explicit container-interface binding; requires `API_AUTH_MODE=team` |
| Any other value | Startup error before database I/O |

Empty-host shorthand, IPv6 wildcard, hostnames, other interfaces/ports and padded
values are rejected instead of silently widening access. Development token mode
cannot use the container-interface binding. The existing team/owner auth,
Origin/CSRF, approval and publisher handlers are reused without weaker gates.
Port 8080 matches the existing dedicated GitHub OAuth callback contract.

A future release Compose must pair container settings
`API_LISTEN_ADDRESS=0.0.0.0:8080` and `API_AUTH_MODE=team` with host port publishing
`127.0.0.1:8080:8080`. Do not use the container binding for normal host development
or publish management on all host interfaces. This environment option alone
neither establishes a Docker boundary nor prevents a trusted operator from
misconfiguring host port publication. The release packaging must validate it.

## Planned startup and readiness acceptance

1. Validate private configuration, persistent path ownership/permissions and
   explicit mode before spawning processes. Do not read ambient Courier secrets.
2. Start private PostgreSQL; wait within a bounded startup deadline. Keep its
   port unpublished and key/config/journal paths separate from database files.
3. Run the existing tracked migrator once per startup to apply pending versions;
   a second start applies zero when current. Fail closed on unknown version or
   checksum mismatch; no raw migration replay or data reset.
4. Reconcile durable runner/publication state and unknown prior shutdown before
   enabling claims. Unknown termination remains quarantined/NEEDS_HUMAN, with
   quota/slots held and no blind operation replay.
5. Start authenticated API with embedded build assets and explicitly configured
   worker mode. Do not activate a billed provider or manufacture a native-ready
   profile. Optional webhook ingress stays off until explicitly configured.
6. Advertise appliance readiness only after required startup gates have passed.
   Current `/healthz` and `/readyz` remain API liveness and a database `SELECT 1`
   check; they do not by themselves prove supervisor, migration or runtime health.

## Planned shutdown and restart acceptance

- Stop readiness and new claims first, then signal worker/API/optional receiver.
- Wait for actual execution teardown and persist stop/evidence. An uncertain
  runtime must leave durable quarantine and human-intervention state; never
  release quota or call it CANCELLED because a deadline/lease expired.
- Stop PostgreSQL last after required state is durable. Handle any child crash
  through coordinated shutdown, not an unrestricted automatic restart loop.
- Restart against the same volume without reinitializing identity, encryption
  keys, credentials, tasks/runs or approvals. Reconcile before resuming claims.

The trusted manager alone may control Docker. No privileged Docker-in-Docker,
public Docker control, untrusted workload socket mounts, account-bearing images
or full HOME/Keychain mounts. Runtime image/authentication contracts and online
Developer capability remain separately verified later slices.

## Remaining L1 work and checks

Issue #61 tracks pinned multi-stage ARM64 images, release-specific Compose,
supervision, persistent private volume, first-owner setup/recovery, health and
readiness, and disposable installation/restart/shutdown tests. The developer
Compose file is not a release appliance. Tests must use an owned disposable
install, not the owner's PostgreSQL/schema/config.

Prove first start and repeat start, idempotent migration, failure/checksum
rollback, unexpected process exit, graceful stop, persistence across restart,
unknown-stop refusal to resume and cleanup. Record actual image/architecture and
commands. Backup/restore and clean-Mac release acceptance remain tracked release
gates; no v1-complete claim follows from this listener change.

L1A tests table-drive allowed/rejected addresses and require unsafe container
mode to fail before DB configuration is used. Required Go unit/race/vet checks
and observed availability are recorded below. No dependency, UI, quota, provider,
workflow assertion, application data or schema migration changes in this slice.

## L1A validation evidence

- Go 1.27.5: `go test -race ./cmd/api -count=1 -v` passed, including all 13
  address/auth combinations and rejection before DB I/O.
- `go test ./... -count=1`, `go test -race ./... -count=1`, and `go vet ./...`
  passed sequentially. No existing assertion or deadline was changed.
- `sh -n scripts/test-container-listener.sh` and `git diff --check` passed.
- The opt-in listener script cross-built the Linux ARM64 API and ran it alongside
  PG19 in one owned temporary container. Random management host port was
  loopback-only; PG port unpublished. Health/readiness were reachable,
  unauthenticated management returned 401, development-mode wildcard startup
  failed before DB access, SIGTERM stopped API with exit0 and PG stayed healthy.

Reproduce with a locally present digest-pinned official PostgreSQL image:

```sh
API_CONTAINER_TEST_IMAGE=postgres@sha256:a3b48114862b375a73475637947e96ac529f8833eb805f85e9b3c7257e5f03e8 \
  sh scripts/test-container-listener.sh
```

This developer check requires Go, Docker and curl on the host; it does not claim
Docker-only user installation. It deliberately builds without embedded UI and
uses `agent_orchestrator_test_listener` in an ephemeral fixture DB, not the
application schema. No task/runtime, migration or OAuth call is made. The script
cleans its container/tmp files on success/failure; a Docker daemon outage or host
kill still requires operator cleanup and is not reported as successful cleanup.

The old temporary Go cache had empty extracted source/module directories and
initial checks failed at setup, not assertions. A new dedicated cache restored
pinned toolchain/dependencies without modifying go.mod/go.sum:
`GOMODCACHE=/private/tmp/gao61-mod`, `GOCACHE=/private/tmp/gao61-build`, standard
`GOPROXY=https://proxy.golang.org,direct`. PATH included that toolchain's bin for
nested offline Go fixture commands; version remained 1.27.5. No dependency or
checksum gate was relaxed. No frontend change; Web/browser suites were not rerun
for this slice. Full application installation/restart/backup remains unverified.

## ARM64 image and Compose (#63)

From the repository root on Docker Desktop for Apple Silicon:

```sh
docker compose -f deployments/appliance.compose.yaml up --build --wait
docker compose -f deployments/appliance.compose.yaml stop
```

Open http://127.0.0.1:8080. The build uses pinned Node, Go and PostgreSQL
images and embeds the React build in the API binary. The named volume keeps
PostgreSQL state when the container is stopped or recreated. Keep the same
Compose project name when restarting. Docker Compose `down -v` deletes that
project's volume.

The startup script initializes a fresh cluster with peer authentication on a
private Unix socket, waits for PostgreSQL, and runs the tracked migrator before
launching the API and worker. On shutdown it signals the Go processes and waits
for them before stopping PostgreSQL. An unexpected child exit stops the
container so the failure is visible in Compose logs.

The image starts the worker in handoff-only mode. The embedded UI and health
endpoint are available at first boot. Owner OAuth provisioning, provider runtime
images, webhook ingress and recovery of externally executing jobs remain
separate work. Use this Compose file with its own volume rather than pointing it
at the developer PostgreSQL installation.

The disposable `gao63-smoke` Compose project verified an ARM64 image, host port
8080 bound to loopback, healthy API and embedded asset references. The service
exited with status zero on Compose stop. Recreating the container with its
original volume preserved every migration ledger version and timestamp.
The migrator reported zero newly applied versions. The test container, network
and volume were removed afterward.

## Supervisor lifecycle (#65)

Compose readiness requires the PostgreSQL, API and handoff worker processes to
be present and the API's database probe to return HTTP 200. The supervisor
removes its readiness marker as shutdown begins. It sends SIGTERM to the
application processes first. The API waits for HTTP shutdown before closing
its database pool. The supervisor allows 12 seconds for application shutdown,
then escalates to SIGKILL and reports failure if needed. PostgreSQL receives
its fast shutdown signal after the application processes exit, with 20 seconds
to stop within the Compose grace period of 45 seconds.

If a child exits unexpectedly, the supervisor brings down the other processes
and exits nonzero. Starting the service again reuses the same PostgreSQL volume
and runs the tracked migrator. The worker retains its existing expired-lease
reconciliation and starts in `handoff-only` mode. Readiness covers the local
processes and database probe. Recovery of external model jobs remains a
separate milestone.

Run the lifecycle test from the repository root with Docker Desktop running
and port 8080 available:

```sh
bash scripts/test-appliance-supervisor.sh
```

The script builds the image and starts a disposable Compose project. It checks
clean stop and container recreation, kills the handoff worker to check failure
propagation, then suspends the worker to verify that shutdown escalates when it
cannot handle SIGTERM. After each restart it compares the database identity and
the complete migration ledger, including checksums and timestamps. Its cleanup removes only the disposable project's resources.

Validation on Docker Desktop with the ARM64 image passed for all three
shutdown and restart paths. The disposable container, network and volume were
removed. `go test ./... -count=1`, `go test -race ./... -count=1`,
`go vet ./...`, shell syntax checks and `git diff --check` passed.

## Private appliance state (#67)

Compose creates an `appliance-state` named volume alongside `appliance-data`.
The service user owns the state directories with mode `0700`.

| Container path | Purpose |
| --- | --- |
| `/var/lib/gao/config` | Persistent directory for operator-managed configuration files |
| `/var/lib/gao/keys/credential.key` | Appliance vault key, passed to the API through `GAO_CREDENTIAL_KEY_FILE` |
| `/var/lib/gao/journal` | Durable runner state directory passed to the worker |

The appliance generates the vault key on first use with mode `0600` and
publishes it atomically. It stores a fingerprint in the PostgreSQL data volume
before starting the services. An existing installation with no fingerprint
initializes once. A missing, invalid or mismatched key on a paired installation
stops startup. Restore the original matching state volume to recover access.
Keep both volumes together when backing up or restoring the installation and
protect the state backup as credential material. Keep the Compose project name
stable during upgrades so Compose reuses both volumes.

The worker stays `handoff-only`, so the persistent journal path is provisioned
for later execution modes. The OAuth configuration below is loaded at startup.

The Compose lifecycle check writes synthetic configuration and journal files
into a disposable installation, then compares them and the key across
recreation and restart without printing key material. It also verifies that
startup rejects a missing key and recovers after the original key is restored.

Validation passed on Docker Desktop ARM64. A separate offline image check
also rejected a different key and a key with mode `0644`, then accepted the
original key restored to mode `0600`. The Compose project, its two volumes and
network were removed after the test. Go unit tests, race tests and vet passed.

## GitHub OAuth configuration (#69)

Register a dedicated [GitHub OAuth app](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/creating-an-oauth-app).
Set its homepage to `http://127.0.0.1:8080` and the authorization callback to
`http://127.0.0.1:8080/v1/ui/auth/github/callback`. Keep the browser on
`127.0.0.1` so the browser sends the OAuth flow cookie on the callback.

From the repository root, create your private configuration once:

```sh
(umask 077; cp -n .env.example .env)
chmod 600 .env
```

Edit `.env` and fill `GAO_GITHUB_CLIENT_ID` and `GAO_GITHUB_CLIENT_SECRET`.
Leave both blank when using the appliance without GitHub OAuth. Git ignores
`.env`, and the appliance Dockerfile excludes it from the build context.

```sh
docker compose --env-file .env -f deployments/appliance.compose.yaml up -d --build --wait
```

After editing `.env`, run the same command to apply changes by recreating the
container. A plain restart retains the previous environment. Keep the same
Compose project name to retain the database and state volumes.

A complete pair from Compose takes precedence over an existing private
`/var/lib/gao/config/github-oauth` file. With both variables empty, an existing
volume file still works. If neither source has credentials, CLI pairing
remains available. A partial or malformed pair fails startup. These are
server-side values. Operators with Docker access can inspect the container
configuration, so protect Docker access and avoid sharing resolved Compose
output or inspection dumps.

For a fresh, unclaimed installation, generate a one-use first-owner code:

```sh
docker compose -f deployments/appliance.compose.yaml exec -u postgres appliance \
  env 'DATABASE_URL=postgresql://postgres@/postgres?host=/run/postgresql&sslmode=disable' \
  /opt/gao/bin/owner-setup
```

Enter the code at [local sign-in](http://127.0.0.1:8080/login) and complete
GitHub consent. For an installation that already contains users, see the
[explicit existing-user setup procedure](github-login.md#run-and-claim-the-installation).
The worker stays in `handoff-only` mode.

The disposable ARM64 Compose check verifies that GitHub sign-in is absent
before configuration and available after recreating the container with the
same volumes. It issues a first-owner code and validates the configured client
ID, loopback callback and PKCE method in the authorization URL without
following that URL. The client secret is absent from the response. Separate
offline checks verified rejection of incomplete files, broad permissions and
symlinks. GitHub consent and token exchange with a real OAuth app require
credentials supplied by the operator.

## L1 acceptance checks (#74)

Run `bash scripts/test-appliance-supervisor.sh` from the repository root.
The script uses a disposable Compose project and a random host loopback port.
HTTP requests keep the normal appliance host and callback URL through cURL's
connection override. The script requires Compose support for `!override`.

In addition to shutdown and volume checks, the script issues a first-owner
code, recreates the appliance to apply updated OAuth settings, and uses the
same code to start authorization. This exercises application data across
container replacement. Live GitHub consent and token exchange are separate
operator checks.

For the migration failure case, the script builds a test-only image from
the checked-out commit with one comment appended to an already-applied
migration. It verifies that startup exits nonzero with a checksum error.
It then starts the original image on the same volumes and compares the
database identity, migration ledger and private state to the initial hashes.
The worker runs in handoff-only mode throughout.
