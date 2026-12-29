#!/bin/bash
# Run from the repository root. Requires Docker Compose and a free port 8080.
set -euo pipefail

project="gao-supervisor-$(date +%s)-$$"
fixture_env=$(mktemp)
unset GAO_GITHUB_CLIENT_ID GAO_GITHUB_CLIENT_SECRET
compose=(docker compose --env-file "$fixture_env" -p "$project" -f deployments/appliance.compose.yaml)
cleanup() {
    local status=$?
    if ((status)); then
        "${compose[@]}" logs appliance >&2 || true
    fi
    "${compose[@]}" down --volumes || status=1
    rm -f "$fixture_env"
    exit "$status"
}
trap cleanup EXIT

start() {
    "${compose[@]}" up -d --wait --wait-timeout 90
    container=$("${compose[@]}" ps -q appliance)
    curl -fsS --max-time 5 http://127.0.0.1:8080/readyz >/dev/null
}

database_state() {
    "${compose[@]}" exec -T -u postgres appliance psql -X -v ON_ERROR_STOP=1 \
        -h /run/postgresql -At \
        -c 'SELECT system_identifier FROM pg_control_system()' \
        -c 'SELECT version, sha256, applied_at FROM agent_orchestrator.schema_migrations ORDER BY version'
}

"${compose[@]}" build
start
before=$(database_state)
[[ -n $before ]]
as_service() {
    "${compose[@]}" exec -T -u postgres appliance bash -ec "$1"
}
as_service '
    umask 077
    printf fixture-config > /var/lib/gao/config/test-fixture
    printf fixture-journal > /var/lib/gao/journal/test-fixture
'
state_snapshot() {
    as_service '
        for path in /var/lib/gao/{config,keys,journal}; do
            [[ $(stat -c "%a" "$path") == 700 && -O $path ]]
        done
        [[ $(stat -c "%a" /var/lib/gao/keys/credential.key) == 600 ]]
        sha256sum /var/lib/gao/{config/test-fixture,keys/credential.key,journal/test-fixture}
    '
}
private_before=$(state_snapshot)
[[ -n $private_before ]]
"${compose[@]}" exec -T appliance bash -ec '
    mapfile -t pids < /run/postgresql/gao-services
    tr "\0" " " < "/proc/${pids[1]}/cmdline" | grep -q -- --handoff-only
'

"${compose[@]}" stop
[[ $(docker inspect -f '{{.State.ExitCode}}' "$container") == 0 ]]
"${compose[@]}" rm -f appliance
start
[[ $(database_state) == "$before" ]]
[[ $(state_snapshot) == "$private_before" ]]
"${compose[@]}" logs appliance | grep 'applied=0'

# Kill the worker. Supervision must stop the API and database and exit nonzero.
"${compose[@]}" exec -T -u postgres appliance bash -ec '
    mapfile -t pids < /run/postgresql/gao-services
    kill -KILL "${pids[1]}"
'
for ((attempt=0; attempt<40; attempt++)); do
    if [[ $(docker inspect -f '{{.State.Running}}' "$container") == false ]]; then
        break
    fi
    sleep 1
done
[[ $(docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' "$container") == 'exited 1' ]]
"${compose[@]}" logs appliance | grep 'An appliance process exited unexpectedly'
start
[[ $(database_state) == "$before" ]]
# Simulate a worker that cannot respond to SIGTERM.
"${compose[@]}" exec -T -u postgres appliance bash -ec '
    mapfile -t pids < /run/postgresql/gao-services
    kill -STOP "${pids[1]}"
'
"${compose[@]}" stop
[[ $(docker inspect -f '{{.State.ExitCode}}' "$container") == 1 ]]
"${compose[@]}" logs appliance | grep 'Application shutdown timed out'
start
[[ $(database_state) == "$before" ]]
[[ $(state_snapshot) == "$private_before" ]]

# A missing key on an initialized data volume must stop startup, not rotate it.
as_service 'mv /var/lib/gao/keys/credential.key /var/lib/gao/keys/credential.saved'
"${compose[@]}" stop
"${compose[@]}" start
for ((attempt=0; attempt<15; attempt++)); do
    if [[ $(docker inspect -f '{{.State.Running}}' "$container") == false ]]; then
        break
    fi
    sleep 1
done
[[ $(docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' "$container") == 'exited 1' ]]
"${compose[@]}" logs appliance | grep -q 'Appliance credential key is missing'
"${compose[@]}" run --rm --no-deps --user postgres --entrypoint /bin/bash appliance -ec '
    test ! -e /var/lib/gao/keys/credential.key
    mv /var/lib/gao/keys/credential.saved /var/lib/gao/keys/credential.key
'
start
[[ $(database_state) == "$before" ]]
[[ $(state_snapshot) == "$private_before" ]]
echo 'PASS: supervisor lifecycle, private state persistence, missing-key rejection and handoff-only worker'

origin=http://127.0.0.1:8080
auth_url="$origin/v1/ui/auth/github"
[[ $(curl -sS --max-time 5 -o /dev/null -w '%{http_code}' "$auth_url") == 404 ]]
as_service '
    umask 077
    printf "%s\n" synthetic-client synthetic-secret > /var/lib/gao/config/github-oauth
'
"${compose[@]}" stop
"${compose[@]}" rm -f appliance
start
[[ $(curl -fsS --max-time 5 "$auth_url") == *'"configured":true'* ]]
verify_authorize() {
    setup=$("${compose[@]}" exec -T -u postgres appliance env \
        'DATABASE_URL=postgresql://postgres@/postgres?host=/run/postgresql&sslmode=disable' \
        /opt/gao/bin/owner-setup)
    code=$(sed -n 's/.*"setup_code":"\([A-Za-z0-9_-]*\)".*/\1/p' <<< "$setup")
    [[ -n $code ]]
    authorize=$(curl -fsS --max-time 5 -H "Origin: $origin" \
        -H 'Content-Type: application/json' --data "{\"setup_code\":\"$code\"}" "$auth_url/start")
    [[ $authorize == *'https://github.com/login/oauth/authorize?'* &&
       $authorize == *"client_id=$1"* &&
       $authorize == *'redirect_uri=http%3A%2F%2F127.0.0.1%3A8080%2Fv1%2Fui%2Fauth%2Fgithub%2Fcallback'* &&
       $authorize == *'code_challenge_method=S256'* &&
       $authorize != *"$2"* ]]
}
verify_authorize synthetic-client synthetic-secret
[[ $(database_state) == "$before" && $(state_snapshot) == "$private_before" ]]
echo 'PASS: persistent appliance OAuth configuration and offline first-owner authorization start'

printf '%s\n' GAO_GITHUB_CLIENT_ID=env-client GAO_GITHUB_CLIENT_SECRET=env-secret > "$fixture_env"
start
verify_authorize env-client env-secret
[[ $(database_state) == "$before" && $(state_snapshot) == "$private_before" ]]
as_service 'grep -qx synthetic-client /var/lib/gao/config/github-oauth'
echo 'PASS: .env OAuth overrides the persisted file without modifying it'
