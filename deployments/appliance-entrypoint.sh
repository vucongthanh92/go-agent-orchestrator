#!/bin/bash
set -euo pipefail

socket_dir=/run/postgresql
state_dir=/var/lib/gao
dispatch_socket_dir=/run/gao-dispatch-db
if [[ $(id -u) == 0 ]]; then
    install -d -m 0700 -o postgres -g postgres "$PGDATA" "$socket_dir" "$state_dir"
    if [[ ${GAO_APPLIANCE_DISPATCH_ENABLED:-} == true ]]; then
        install -d -m 0711 -o postgres -g postgres "$dispatch_socket_dir"
    fi
    exec gosu postgres /bin/bash "$0"
fi

export DATABASE_URL='postgresql://postgres@/postgres?host=/run/postgresql&sslmode=disable'
export API_AUTH_MODE=team API_LISTEN_ADDRESS=0.0.0.0:8080
export LOCAL_UI_ORIGIN=http://127.0.0.1:8080
export GAO_CREDENTIAL_KEY_FILE="$state_dir/keys/credential.key"

db_pid=''
app_pids=()
services_started=0
ready_file="$socket_dir/gao-services"
rm -f "$ready_file"

# Bash reaps background children while this loop runs. Bound the time before
# escalation so Docker's grace period still leaves time to stop PostgreSQL.
await_exit() {
    local deadline=$((SECONDS + $1))
    shift
    local pid
    while :; do
        for pid in "$@"; do
            if kill -0 "$pid" 2>/dev/null; then
                break
            fi
        done
        if ! kill -0 "$pid" 2>/dev/null; then
            return 0
        fi
        if ((SECONDS >= deadline)); then
            return 1
        fi
        sleep 0.1
    done
}

shutdown() {
    local status=$?
    trap - EXIT
    trap '' TERM INT
    rm -f "$ready_file"
    if (( ${#app_pids[@]} > 0 )); then
        kill -TERM "${app_pids[@]}" 2>/dev/null || true
        if ! await_exit 12 "${app_pids[@]}"; then
            echo 'Application shutdown timed out' >&2
            kill -KILL "${app_pids[@]}" 2>/dev/null || true
            status=1
        fi
        for pid in "${app_pids[@]}"; do
            if ! wait "$pid" && ((services_started)); then
                status=1
            fi
        done
    fi
    if [[ -n $db_pid ]]; then
        kill -INT "$db_pid" 2>/dev/null || true
        if await_exit 20 "$db_pid"; then
            wait "$db_pid" || status=1
        else
            echo 'PostgreSQL shutdown timed out' >&2
            status=1
        fi
    fi
    exit "$status"
}
trap shutdown EXIT
trap 'exit 0' TERM INT

if [[ ! -s $PGDATA/PG_VERSION ]]; then
    initdb --auth-local=peer --auth-host=scram-sha-256 --username=postgres &
    app_pids=("$!")
    wait "${app_pids[0]}"
    app_pids=()
fi
# Initialize private state before starting the database or any application.
# shellcheck source=deployments/appliance-storage.sh
source /opt/gao/storage
# shellcheck source=deployments/appliance-oauth.sh
source /opt/gao/oauth

postgres_args=(-c listen_addresses='')
if [[ ${GAO_APPLIANCE_DISPATCH_ENABLED:-} == true ]]; then
    # The database remains Unix-socket-only. The extra volume is visible only
    # to the trusted dispatch worker. Peer authentication admits its root UID.
    printf 'local postgres postgres peer map=gao_dispatch\n' > "$socket_dir/dispatch-hba.conf"
    printf 'gao_dispatch postgres postgres\ngao_dispatch root postgres\n' > "$socket_dir/dispatch-ident.conf"
    postgres_args+=(-c "unix_socket_directories=$socket_dir,$dispatch_socket_dir"
        -c "hba_file=$socket_dir/dispatch-hba.conf" -c "ident_file=$socket_dir/dispatch-ident.conf")
else
    postgres_args+=(-c "unix_socket_directories=$socket_dir")
fi
postgres "${postgres_args[@]}" &
db_pid=$!
for ((attempt=0; attempt<30; attempt++)); do
    if pg_isready -q -h "$socket_dir" -U postgres; then
        break
    fi
    kill -0 "$db_pid"
    sleep 1
done
pg_isready -q -h "$socket_dir" -U postgres

/opt/gao/bin/migrate &
migration_pid=$!
app_pids=("$migration_pid")
wait "$migration_pid"
app_pids=()

read_app_client_id=${GAO_GITHUB_READ_APP_CLIENT_ID:-}
publish_app_client_id=${GAO_GITHUB_PUBLISH_APP_CLIENT_ID:-}
jira_connections_enabled=${GAO_JIRA_CONNECTIONS_ENABLED:-}
unset GAO_GITHUB_READ_APP_CLIENT_ID GAO_GITHUB_PUBLISH_APP_CLIENT_ID GAO_JIRA_CONNECTIONS_ENABLED GAO_JIRA_CONNECTIONS_FILE
if [[ ${GAO_APPLIANCE_DISPATCH_ENABLED:-} != true ]]; then
    /opt/gao/bin/worker --worker-id appliance --handoff-only --runner-state-dir "$state_dir/journal" &
    app_pids+=("$!")
fi
(
    if (( ${#oauth_settings[@]} )); then
        export LOCAL_GITHUB_LOGIN=true
        export GAO_GITHUB_CLIENT_ID="${oauth_settings[0]}"
        export GAO_GITHUB_CLIENT_SECRET="${oauth_settings[1]}"
    fi
    if [[ -n $read_app_client_id ]]; then
        export GAO_GITHUB_READ_APP_CLIENT_ID="$read_app_client_id"
        export GAO_GITHUB_READ_APP_KEY_FILE="$state_dir/config/github-read-app.pem"
    fi
    if [[ -n $publish_app_client_id ]]; then
        export GAO_GITHUB_PUBLISH_APP_CLIENT_ID="$publish_app_client_id"
        export GAO_GITHUB_PUBLISH_APP_KEY_FILE="$state_dir/config/github-publish-app.pem"
    fi
    if [[ $jira_connections_enabled == true ]]; then
        export GAO_JIRA_CONNECTIONS_FILE="$state_dir/config/jira-connections.json"
    fi
    exec /opt/gao/bin/api
) &
app_pids+=("$!")
services_started=1
printf '%s\n' "$db_pid" "${app_pids[@]}" > "$ready_file"
# A child can exit before wait -n begins. Check all children first and keep
# monitoring even when Bash has already collected a child's exit status.
while :; do
    for pid in "$db_pid" "${app_pids[@]}"; do
        if ! kill -0 "$pid" 2>/dev/null; then
            echo "An appliance process exited unexpectedly (PID $pid)" >&2
            exit 1
        fi
    done
    sleep 0.25
done
