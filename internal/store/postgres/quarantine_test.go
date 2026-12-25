package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func TestWorkerQuarantinesUnknownTermination(t *testing.T) {
	dsn := os.Getenv("RECOVERY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires agent_orchestrator_test_recovery_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_recovery_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const user = "00000000-0000-0000-0000-000000000002"
	for _, sql := range []string{
		"INSERT INTO project_members VALUES('" + project + "','" + user + "','developer')",
		"INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES('" + project + "','" + user + "',10)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := Leases{DB: db, EnforceQuota: true}
	var claimed worker.Claim
	w := worker.Worker{Store: store, ID: "uncertain-worker", LeaseSeconds: 30, Heartbeat: time.Second}
	found, err := w.RunOnce(ctx, func(ctx context.Context, run worker.Claim) (string, error) {
		claimed = run
		if _, err := (Tasks{DB: db}).CancelRun(ctx, project, user, run.ID); err != nil {
			return "", err
		}
		return "", worker.ErrTerminationUnconfirmed
	})
	if !found || !errors.Is(err, worker.ErrTerminationUnconfirmed) {
		t.Fatalf("unknown stop not quarantined %t %v", found, err)
	}
	var state, reason string
	var held bool
	var fence int64
	if err := db.Raw("SELECT state,stop_reason,worker_id IS NOT NULL,fence_token FROM runs WHERE id=?", claimed.ID).Row().Scan(&state, &reason, &held, &fence); err != nil || state != "NEEDS_HUMAN" || reason != "TERMINATION_UNCONFIRMED" || !held || fence != claimed.Fence+1 {
		t.Fatalf("invalid quarantine %s %s %t %d %v", state, reason, held, fence, err)
	}
	usage, err := (Team{DB: db}).Usage(ctx, project, user)
	if err != nil || usage.ReservedUnits != 1 || usage.UsedUnits != 0 {
		t.Fatalf("uncertain usage released %+v %v", usage, err)
	}
	if ok, err := store.ConfirmCancelled(ctx, w.ID, claimed); err != nil || ok {
		t.Fatalf("unknown stop declared cancelled %t %v", ok, err)
	}
	if _, found, err := store.Claim(ctx, "replacement", 30); err != nil || found {
		t.Fatalf("quarantined workspace duplicated %t %v", found, err)
	}
}
