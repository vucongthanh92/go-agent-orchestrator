#!/bin/sh
# Opt-in trusted API listener check; no application migrations, tasks or models.
set -eu
: "${API_CONTAINER_TEST_IMAGE:?Set a locally available digest-pinned PostgreSQL image}"
case "$API_CONTAINER_TEST_IMAGE" in
 sha256:*|*@sha256:*) ;;
 *) echo 'Digest-pinned local image required' >&2; exit 2 ;;
esac
architecture=$(docker image inspect "$API_CONTAINER_TEST_IMAGE" --format '{{.Architecture}}')
case "$architecture" in arm64|amd64) ;; *) echo 'Unsupported fixture architecture' >&2; exit 2 ;; esac
fixture_dir=$(mktemp -d)
container="gao-listener-test-$$"
created=0
api_exec_pid=''
cleanup() {
 cleanup_result=$?
 trap - EXIT
 if [ "$created" -eq 1 ] && ! docker rm -f "$container" >/dev/null; then
  echo 'Fixture container cleanup failed' >&2
  cleanup_result=1
 fi
 if [ -n "$api_exec_pid" ]; then wait "$api_exec_pid" 2>/dev/null || true; fi
 rm -rf "$fixture_dir" || cleanup_result=1
 exit "$cleanup_result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
GOOS=linux GOARCH="$architecture" CGO_ENABLED=0 go build -o "$fixture_dir/api" ./cmd/api
docker run -d --name "$container" --pull never \
 --cpus 1 --memory 512m --pids-limit 128 \
 -e POSTGRES_USER=fixture -e POSTGRES_PASSWORD=fixture-only -e POSTGRES_DB=fixture \
 --publish 127.0.0.1::8080 --tmpfs /var/lib/postgresql \
 "$API_CONTAINER_TEST_IMAGE" >/dev/null
created=1
ready=0
for attempt in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30; do
 if docker exec "$container" pg_isready -h 127.0.0.1 -U fixture -d fixture >/dev/null 2>&1; then ready=1; break; fi
 sleep 1
done
[ "$ready" -eq 1 ] || { echo 'Fixture database not ready' >&2; exit 1; }
docker exec "$container" psql -U fixture -d fixture -v ON_ERROR_STOP=1 -qc 'CREATE SCHEMA agent_orchestrator_test_listener'
docker cp "$fixture_dir/api" "$container:/tmp/gao-api" >/dev/null
if docker exec -e API_LISTEN_ADDRESS=0.0.0.0:8080 -e API_AUTH_MODE=development \
 -e DATABASE_URL=invalid "$container" /tmp/gao-api >"$fixture_dir/rejected.log" 2>&1; then
 echo 'Unsafe development listener started' >&2; exit 1
fi
case "$(cat "$fixture_dir/rejected.log")" in
 *'container API listener requires API_AUTH_MODE=team'*) ;;
 *) echo 'Listener did not reject development mode before DB I/O' >&2; exit 1 ;;
esac
docker exec -e API_LISTEN_ADDRESS=0.0.0.0:8080 -e API_AUTH_MODE=team \
 -e 'DATABASE_URL=postgresql://fixture:fixture-only@127.0.0.1:5432/fixture?sslmode=disable&search_path=agent_orchestrator_test_listener' \
 "$container" sh -c '/tmp/gao-api & api_pid=$!; printf "%s\n" "$api_pid" > /tmp/gao-api.pid; wait "$api_pid"' \
 >"$fixture_dir/api.log" 2>&1 &
api_exec_pid=$!
published=$(docker port "$container" 8080/tcp)
case "$published" in 127.0.0.1:*) ;; *) echo 'Management port not host-loopback' >&2; exit 1 ;; esac
case "$(docker port "$container")" in *5432*) echo 'Database port was published' >&2; exit 1 ;; esac
ready=0
for attempt in 1 2 3 4 5 6 7 8 9 10; do
 if curl -fsS --max-time 2 "http://$published/readyz" >/dev/null 2>&1; then ready=1; break; fi
 sleep 1
done
[ "$ready" -eq 1 ] || { echo 'Fixture API not ready' >&2; exit 1; }
curl -fsS --max-time 2 "http://$published/healthz" >/dev/null
code=$(curl -sS --max-time 2 -o /dev/null -w '%{http_code}' "http://$published/v1/runs/00000000-0000-0000-0000-000000000001")
[ "$code" = 401 ] || { echo 'Unauthenticated management request not rejected' >&2; exit 1; }
docker exec "$container" sh -c 'kill -TERM "$(cat /tmp/gao-api.pid)"'
wait "$api_exec_pid"
api_exec_pid=''
if curl -fsS --max-time 2 "http://$published/healthz" >/dev/null 2>&1; then
 echo 'API still listening after shutdown' >&2; exit 1
fi
docker exec "$container" pg_isready -h 127.0.0.1 -U fixture -d fixture >/dev/null
docker exec "$container" psql -U fixture -d fixture -v ON_ERROR_STOP=1 -qc 'DROP SCHEMA agent_orchestrator_test_listener'
printf '%s\n' 'PASS: container listener, host loopback, private PG, team auth, graceful API stop'
