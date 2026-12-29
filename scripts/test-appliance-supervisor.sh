#!/bin/bash
# Run from the repository root. Requires Docker Compose and a free port 8080.
set -euo pipefail

project="gao-supervisor-$(date +%s)-$$"
compose=(docker compose -p "$project" -f deployments/appliance.compose.yaml)
cleanup() {
    local status=$?
    if ((status)); then
        "${compose[@]}" logs appliance >&2 || true
    fi
    "${compose[@]}" down --volumes || exit 1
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
"${compose[@]}" exec -T appliance bash -ec '
    mapfile -t pids < /run/postgresql/gao-services
    tr "\0" " " < "/proc/${pids[1]}/cmdline" | grep -q -- --handoff-only
'

"${compose[@]}" stop
[[ $(docker inspect -f '{{.State.ExitCode}}' "$container") == 0 ]]
"${compose[@]}" rm -f appliance
start
[[ $(database_state) == "$before" ]]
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
echo 'PASS: graceful stop, child failure, shutdown escalation, restart and handoff-only worker'
