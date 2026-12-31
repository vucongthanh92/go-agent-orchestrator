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

pg_dsn="${TEST_PG_DATABASE_URL:-$TEST_DATABASE_URL}"

run_id="$(date +%Y%m%d%H%M%S)_$$"
schema=''
created=0
cleanup() {
  [ "$created" -eq 1 ] || return 0
  case "$schema" in
    agent_orchestrator_test_*)
      docker exec "$TEST_PG_CONTAINER" psql -X "$pg_dsn" -v ON_ERROR_STOP=1 -q \
        -c "SET client_min_messages=warning; DROP SCHEMA IF EXISTS \"$schema\" CASCADE" || return 1
      schema=''
      created=0
      ;;
  esac
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
run_case() {
  prefix="$1"
  variable="$2"
  package="$3"
  pattern="$4"
  schema="${prefix}${run_id}"
  created=0
  docker exec -i "$TEST_PG_CONTAINER" psql -X "$pg_dsn" -v ON_ERROR_STOP=1 -qc "CREATE SCHEMA $schema"
  created=1
  if [ "$pattern" != TestTrackedMigrations ]; then
    for migration in migrations/*.up.sql; do
      docker exec -i -e "PGOPTIONS=-c search_path=$schema,public" "$TEST_PG_CONTAINER" \
        psql -X "$pg_dsn" -v ON_ERROR_STOP=1 -q < "$migration"
    done
    if [ "$pattern" != TestGitHubOwnerOffline ] && [ "$pattern" != TestGitHubOwnerExisting ] && [ "$pattern" != TestL2WorkspaceAcceptance ] && [ "$pattern" != TestExecutionProfile ] && [ "$pattern" != TestTrustedCheckout ] && [ "$pattern" != TestDraftPublisher ]; then
      docker exec -i -e "PGOPTIONS=-c search_path=$schema,public" "$TEST_PG_CONTAINER" psql -X "$pg_dsn" -v ON_ERROR_STOP=1 -q < migrations/tests/run_leases_seed.sql
    fi
  fi
  printf 'Testing %s in schema %s\n' "$pattern" "$schema"
  env "$variable=$TEST_DATABASE_URL${separator}search_path=$schema" \
    go test -race "$package" -run "^$pattern$" -count=1 -v
  cleanup
}

case "${TEST_CASE:-all}" in
 quota-tail)
 run_case agent_orchestrator_test_dispatch_ DISPATCH_TEST_DATABASE_URL ./internal/store/postgres TestQuotaTailContention
 exit ;;
 l2)
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_l2_ L2_ACCEPTANCE_TEST_DATABASE_URL ./internal/httpapi TestL2WorkspaceAcceptance
 exit ;;
 execution-profile)
 run_case agent_orchestrator_test_execution_profile_ EXECUTION_PROFILE_TEST_DATABASE_URL ./internal/httpapi TestExecutionProfile
 exit ;;
 owner-recovery)
 run_case agent_orchestrator_test_owner_recovery_ OWNER_RECOVERY_TEST_DATABASE_URL ./internal/store/postgres TestOwnerRunRecovery
 exit ;;
 appliance-dispatch)
 run_case agent_orchestrator_test_appliance_dispatch_ APPLIANCE_DISPATCH_TEST_DATABASE_URL ./internal/store/postgres TestApplianceBudgetDispatch
 exit ;;
 draft-publisher)
 run_case agent_orchestrator_test_draft_ DRAFT_PUBLISH_TEST_DATABASE_URL ./internal/httpapi TestDraftPublisher
 exit ;;
 checkout)
 run_case agent_orchestrator_test_checkout_ CHECKOUT_TEST_DATABASE_URL ./internal/httpapi TestTrustedCheckout
 exit ;;
 lifecycle-api)
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_lifecycle_ WORKSPACE_LIFECYCLE_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceArchiveRestore
 exit ;;
 names-api)
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_workspace_names_ WORKSPACE_NAMES_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceNameEditing
 run_case agent_orchestrator_test_lifecycle_ WORKSPACE_LIFECYCLE_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceArchiveRestore
 exit ;;
 github-ui-api)
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_github_ui_ GITHUB_UI_TEST_DATABASE_URL ./internal/httpapi TestGitHubOwnerOffline
 run_case agent_orchestrator_test_github_ui_ GITHUB_UI_TEST_DATABASE_URL ./internal/httpapi TestGitHubOwnerExisting
 run_case agent_orchestrator_test_workspace_names_ WORKSPACE_NAMES_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceNameEditing
 run_case agent_orchestrator_test_lifecycle_ WORKSPACE_LIFECYCLE_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceArchiveRestore
 exit ;;
 github-ui)
 (cd web && npm run build)
 export GOFLAGS="${GOFLAGS:-} -tags=webassets"
 export GITHUB_UI_BROWSER_TEST=1
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_github_ui_ GITHUB_UI_TEST_DATABASE_URL ./internal/httpapi TestGitHubOwnerOffline
 run_case agent_orchestrator_test_github_ui_ GITHUB_UI_TEST_DATABASE_URL ./internal/httpapi TestGitHubOwnerExisting
 run_case agent_orchestrator_test_workspace_names_ WORKSPACE_NAMES_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceNameEditing
 run_case agent_orchestrator_test_lifecycle_ WORKSPACE_LIFECYCLE_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceArchiveRestore
 exit ;;
 ui-api)
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_ui_ UI_INBOX_TEST_DATABASE_URL ./internal/httpapi TestLocalUIInboxAccess
 exit ;;
 ui)
 (cd web && npm run build)
 export GOFLAGS="${GOFLAGS:-} -tags=webassets"
 export UI_BROWSER_TEST=1
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_ui_ UI_INBOX_TEST_DATABASE_URL ./internal/httpapi TestLocalUIInboxAccess
 exit ;;
 inbox)
 run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
 run_case agent_orchestrator_test_inbox_ INBOX_TEST_DATABASE_URL ./internal/httpapi TestDurableIncomingInbox
 exit ;;
 assigned)
 run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableAssignedFullFlow
 run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableAssignedRoleSwap
 run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableAssignedChangedAssignment
 exit ;;
 cancel-live) run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableLiveCancellation; exit ;;
 safety) run_case agent_orchestrator_test_live_ LIVE_SAFETY_TEST_DATABASE_URL ./internal/store/postgres TestLivePipelineSafety; exit ;;
 live) run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableLiveFullFlow; exit ;;
 all) ;;
 *) echo "TEST_CASE must be all, l2, execution-profile, checkout, draft-publisher, appliance-dispatch, owner-recovery, quota-tail, lifecycle-api, names-api, github-ui, github-ui-api, ui, ui-api, inbox, assigned, live, cancel-live or safety" >&2; exit 2 ;;
esac

run_case agent_orchestrator_test_migrations_ MIGRATION_TEST_DATABASE_URL ./internal/store/postgres TestTrackedMigrations
run_case agent_orchestrator_test_intake_ INTAKE_TEST_DATABASE_URL ./internal/httpapi TestPostgresIntakeIdempotency
run_case agent_orchestrator_test_worker_ WORKER_TEST_DATABASE_URL ./internal/store/postgres TestWorkerPostgresLifecycle
run_case agent_orchestrator_test_cancel_ CANCEL_TEST_DATABASE_URL ./internal/store/postgres TestConfirmedCancellation
run_case agent_orchestrator_test_runtime_ RUNTIME_TEST_DATABASE_URL ./internal/runner TestWorkerOpenCodeCancellation
run_case agent_orchestrator_test_approval_ APPROVAL_TEST_DATABASE_URL ./internal/store/postgres TestDurableApproval
run_case agent_orchestrator_test_recovery_ RECOVERY_TEST_DATABASE_URL ./internal/store/postgres TestRecoveryFencesUnknownRuntime
run_case agent_orchestrator_test_recovery_stop_ RECOVERY_TEST_DATABASE_URL ./internal/store/postgres TestWorkerQuarantinesUnknownTermination
run_case agent_orchestrator_test_team_ TEAM_TEST_DATABASE_URL ./internal/store/postgres TestTeamQuotaConcurrency
run_case agent_orchestrator_test_dispatch_ DISPATCH_TEST_DATABASE_URL ./internal/store/postgres TestDispatchConcurrencyLimits
run_case agent_orchestrator_test_dispatch_ DISPATCH_TEST_DATABASE_URL ./internal/store/postgres TestQuotaTailContention
run_case agent_orchestrator_test_http_ TEAM_HTTP_TEST_DATABASE_URL ./internal/httpapi TestTeamHTTPIsolation
run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableFullFlow
run_case agent_orchestrator_test_fullflow_tamper_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestChangedPRHeadInvalidatesEvidence

run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableLiveFullFlow

run_case agent_orchestrator_test_live_ LIVE_SAFETY_TEST_DATABASE_URL ./internal/store/postgres TestLivePipelineSafety

run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableLiveCancellation

run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableAssignedFullFlow
run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableAssignedRoleSwap
run_case agent_orchestrator_test_fullflow_ FULLFLOW_TEST_DATABASE_URL ./internal/httpapi TestDurableAssignedChangedAssignment

run_case agent_orchestrator_test_inbox_ INBOX_TEST_DATABASE_URL ./internal/httpapi TestDurableIncomingInbox

run_case agent_orchestrator_test_ui_ UI_INBOX_TEST_DATABASE_URL ./internal/httpapi TestLocalUIInboxAccess

run_case agent_orchestrator_test_github_ui_ GITHUB_UI_TEST_DATABASE_URL ./internal/httpapi TestGitHubOwnerOffline
 run_case agent_orchestrator_test_github_ui_ GITHUB_UI_TEST_DATABASE_URL ./internal/httpapi TestGitHubOwnerExisting
 run_case agent_orchestrator_test_workspace_names_ WORKSPACE_NAMES_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceNameEditing
 run_case agent_orchestrator_test_lifecycle_ WORKSPACE_LIFECYCLE_TEST_DATABASE_URL ./internal/httpapi TestWorkspaceArchiveRestore
 run_case agent_orchestrator_test_l2_ L2_ACCEPTANCE_TEST_DATABASE_URL ./internal/httpapi TestL2WorkspaceAcceptance
 run_case agent_orchestrator_test_execution_profile_ EXECUTION_PROFILE_TEST_DATABASE_URL ./internal/httpapi TestExecutionProfile
 run_case agent_orchestrator_test_checkout_ CHECKOUT_TEST_DATABASE_URL ./internal/httpapi TestTrustedCheckout
 run_case agent_orchestrator_test_draft_ DRAFT_PUBLISH_TEST_DATABASE_URL ./internal/httpapi TestDraftPublisher

run_case agent_orchestrator_test_appliance_dispatch_ APPLIANCE_DISPATCH_TEST_DATABASE_URL ./internal/store/postgres TestApplianceBudgetDispatch

run_case agent_orchestrator_test_owner_recovery_ OWNER_RECOVERY_TEST_DATABASE_URL ./internal/store/postgres TestOwnerRunRecovery
