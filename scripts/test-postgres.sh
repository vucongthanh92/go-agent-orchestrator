#!/bin/sh
set -eu

# Run from the repository root against an explicitly supplied local test DB.
: "${TEST_DATABASE_URL:?Set the local PostgreSQL test connection URL}"
: "${TEST_PG_CONTAINER:?Set the container serving that database}"

case "$TEST_DATABASE_URL" in
  *search_path*) echo "Use a test URL without search_path" >&2; exit 2 ;;
esac
case "$TEST_DATABASE_URL" in
  *\?*) separator='&' ;;
  *) separator='?' ;;
esac

run_id="$(date +%Y%m%d%H%M%S)_$$"
run_case() {
  prefix="$1"
  variable="$2"
  package="$3"
  pattern="$4"
  schema="${prefix}${run_id}"
  docker exec -i "$TEST_PG_CONTAINER" psql -X "$TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -qc "CREATE SCHEMA $schema"
  for migration in migrations/*.up.sql migrations/tests/run_leases_seed.sql; do
    docker exec -i -e "PGOPTIONS=-c search_path=$schema,public" "$TEST_PG_CONTAINER" \
      psql -X "$TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -q < "$migration"
  done
  printf 'Testing %s in schema %s\n' "$pattern" "$schema"
  env "$variable=$TEST_DATABASE_URL${separator}search_path=$schema" \
    go test -race "$package" -run "^$pattern$" -count=1 -v
}

run_case m2_intake_check_ INTAKE_TEST_DATABASE_URL ./internal/httpapi TestPostgresIntakeIdempotency
run_case m2_go_worker_check_ WORKER_TEST_DATABASE_URL ./internal/store/postgres TestWorkerPostgresLifecycle
run_case m2_cancel_check_ CANCEL_TEST_DATABASE_URL ./internal/store/postgres TestConfirmedCancellation
run_case m2_runtime_check_ RUNTIME_TEST_DATABASE_URL ./internal/runner TestWorkerOpenCodeCancellation
run_case m2_approval_check_ APPROVAL_TEST_DATABASE_URL ./internal/store/postgres TestDurableApproval
run_case m2_recovery_check_ RECOVERY_TEST_DATABASE_URL ./internal/store/postgres TestRecoveryFencesUnknownRuntime
run_case m5_team_check_ TEAM_TEST_DATABASE_URL ./internal/store/postgres TestTeamQuotaConcurrency
run_case m5_dispatch_check_ DISPATCH_TEST_DATABASE_URL ./internal/store/postgres TestDispatchConcurrencyLimits
run_case m5_http_check_ TEAM_HTTP_TEST_DATABASE_URL ./internal/httpapi TestTeamHTTPIsolation
run_case m5_fullflow_check_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableFullFlow
run_case m5_fullflow_check_tamper_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestChangedPRHeadInvalidatesEvidence
