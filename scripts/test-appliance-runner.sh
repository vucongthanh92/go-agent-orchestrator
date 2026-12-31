#!/bin/bash
# Offline recovery smoke test using disposable containers and a private Compose volume.
set -euo pipefail

: "${GAO_RUNNER_DOCKER_SOCKET:?Set the local Docker socket path}"
: "${GAO_RUNNER_VERIFIER_IMAGE:?Set a locally available pinned verifier image}"
: "${SANDBOX_TEST_IMAGE:?Set a locally available BusyBox image ID}"

project="gao-runner-$(date +%s)-$$"
owned="$project-owned"
mismatch="$project-mismatch"
owner="$(printf 'a%.0s' {1..32})"
other="$(printf 'b%.0s' {1..32})"
label=dev.go-agent-orchestrator.runner-owner
compose=(docker compose --env-file .env.example -p "$project" -f deployments/appliance.compose.yaml
    -f deployments/appliance-runner.compose.yaml --profile runner)
cleanup() {
    local status=$?
    if ((status)); then
        "${compose[@]}" logs runner-worker >&2 || true
    fi
    for name in "$owned" "$mismatch"; do
        if docker container inspect "gao-$name" >/dev/null 2>&1; then
            docker rm -f "gao-$name" >/dev/null || status=1
        fi
    done
    "${compose[@]}" down --volumes --rmi local || status=1
    exit "$status"
}
trap cleanup EXIT

# Read only the mount metadata. The Compose config can contain OAuth settings.
"${compose[@]}" config --format json | python3 -c '
import json, sys
services = json.load(sys.stdin)["services"]
appliance = services["appliance"]
runner = services["runner-worker"]
assert all(v["type"] == "volume" for v in appliance["volumes"])
assert runner["network_mode"] == "none"
assert runner["read_only"]
assert {v["target"] for v in runner["volumes"]} == {
    "/var/lib/gao-runner", "/run/gao-engine/docker.sock"
}
assert set(runner["environment"]) == {
    "GAO_APPLIANCE_RUNNER_OPT_IN", "DOCKER_HOST", "DOCKER_CONFIG", "HOME"
}
'
"${compose[@]}" build runner-worker
"${compose[@]}" up -d --no-deps runner-worker

seed() {
    local job="$1" identity="$2" container="$3"
    printf '{"job_id":"%s","owner":"%s","container_id":"%s","status":"RUNNING"}\n' "$job" "$identity" "$container" |
        "${compose[@]}" run --rm --no-deps -T --entrypoint /bin/sh runner-worker -c '
            umask 077
            mkdir -p "/var/lib/gao-runner/journal/$1"
            cat > "/var/lib/gao-runner/journal/$1/state.json"
        ' runner-smoke "$job"
}
owned_id=$(docker run -d --pull=never --name "gao-$owned" --network none --read-only     --label "$label=$owner" "$SANDBOX_TEST_IMAGE" /bin/sleep 120)
mismatch_id=$(docker run -d --pull=never --name "gao-$mismatch" --network none --read-only     --label "$label=$other" "$SANDBOX_TEST_IMAGE" /bin/sleep 120)
seed "$owned" "$owner" "$owned_id"
seed "$mismatch" "$owner" "$mismatch_id"

"${compose[@]}" restart runner-worker
for ((attempt=0; attempt<30; attempt++)); do
    logs=$("${compose[@]}" logs runner-worker)
    if [[ $logs == *"runner reconciled job_id=$owned"* && $logs == *"runner stop unconfirmed job_id=$mismatch"* ]]; then
        break
    fi
    sleep 1
done
[[ $logs == *"runner reconciled job_id=$owned"* && $logs == *"runner stop unconfirmed job_id=$mismatch"* ]]
[[ -z $(docker ps -aq --filter "name=^/gao-$owned$") ]]
[[ $(docker container inspect --format '{{.State.Running}}' "$mismatch_id") == true ]]
"${compose[@]}" run --rm --no-deps -T --entrypoint /bin/sh runner-worker -c '
    grep -q "\"status\":\"REMOVED\"" "/var/lib/gao-runner/journal/$1/state.json" &&
    grep -q "\"status\":\"QUARANTINED\"" "/var/lib/gao-runner/journal/$2/state.json"
' runner-smoke "$owned" "$mismatch"
echo 'Runner restart reconciliation and quarantine passed'
