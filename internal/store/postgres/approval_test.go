package postgres

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

func TestDurableApproval(t *testing.T) {
	dsn := os.Getenv("APPROVAL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_approval_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_approval_") {
		t.Fatal("unexpected schema")
	}
	const run = "00000000-0000-0000-0000-000000000006"
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	if err := db.Exec("UPDATE runs SET state='WAITING_PLAN_APPROVAL',plan_digest='plan' WHERE id=?", run).Error; err != nil {
		t.Fatal(err)
	}
	store := Tasks{DB: db}
	input := task.Approval{Kind: "plan", Decision: "approved", BaseSHA: "base", PlanDigest: "plan", PolicyDigest: "fixture"}
	got, err := store.Approve(ctx, project, owner, run, input)
	if err != nil || got.State != "TEST_DESIGN" || got.StateVersion != 1 {
		t.Fatalf("approval failed %+v %v", got, err)
	}
	if _, err := store.Approve(ctx, project, owner, run, input); !errors.Is(err, task.ErrKeyConflict) {
		t.Fatalf("stale approval accepted: %v", err)
	}
	var approvals, audit int
	if err := db.Raw("SELECT (SELECT count(*) FROM approvals WHERE run_id=?),(SELECT count(*) FROM audit_events WHERE run_id=?)", run, run).Row().Scan(&approvals, &audit); err != nil || approvals != 1 || audit != 1 {
		t.Fatalf("approval/audit counts %d/%d %v", approvals, audit, err)
	}
}
