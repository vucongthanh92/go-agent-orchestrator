#!/bin/bash
set -euo pipefail

socket_dir=/run/postgresql
if [[ $(id -u) == 0 ]]; then
    install -d -m 0700 -o postgres -g postgres "$PGDATA" "$socket_dir"
    exec gosu postgres /bin/bash "$0"
fi

export DATABASE_URL='postgresql://postgres@/postgres?host=/run/postgresql&sslmode=disable'
export API_AUTH_MODE=team API_LISTEN_ADDRESS=0.0.0.0:8080
export LOCAL_UI_ORIGIN=http://127.0.0.1:8080

db_pid=''
app_pids=()
shutdown() {
    local status=$?
    trap - EXIT
    trap '' TERM INT
    if (( ${#app_pids[@]} > 0 )); then
        kill -TERM "${app_pids[@]}" 2>/dev/null || true
        wait "${app_pids[@]}" || true
    fi
    if [[ -n $db_pid ]]; then
        kill -INT "$db_pid" 2>/dev/null || true
        wait "$db_pid" || status=1
    fi
    exit "$status"
}
trap shutdown EXIT
trap 'exit 0' TERM INT

if [[ ! -s $PGDATA/PG_VERSION ]]; then
    initdb --auth-local=peer --auth-host=scram-sha-256 --username=postgres
fi
postgres -c listen_addresses='' -c "unix_socket_directories=$socket_dir" &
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

/opt/gao/bin/worker --worker-id appliance --handoff-only &
app_pids+=("$!")
/opt/gao/bin/api &
app_pids+=("$!")
wait -n "$db_pid" "${app_pids[@]}"
echo 'An appliance process exited unexpectedly' >&2
exit 1
