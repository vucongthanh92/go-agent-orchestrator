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

func TestConfirmedCancellation(t *testing.T) {
	dsn := os.Getenv("CANCEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable seeded schema")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.WithContext(ctx).Raw("SELECT current_schema()").Row().Scan(&schema); err != nil ||
		!strings.HasPrefix(schema, "agent_orchestrator_test_cancel_") {
		t.Fatal("requires agent_orchestrator_test_cancel_* schema")
	}
	store := Leases{DB: db}
	w := worker.Worker{Store: store, ID: "cancel-test", LeaseSeconds: 3, Heartbeat: 100 * time.Millisecond}
	tasks := Tasks{DB: db}
	var runID string
	found, err := w.RunOnce(ctx, func(stepCtx context.Context, run worker.Claim) (string, error) {
		runID = run.ID
		_, err := tasks.CancelRun(ctx, "00000000-0000-0000-0000-000000000003", "00000000-0000-0000-0000-000000000002", run.ID)
		if err != nil {
			return "", err
		}
		<-stepCtx.Done()
		return "", worker.ErrStoppedAfterCancel
	})
	if !found || err != nil {
		t.Fatalf("cancel failed: found=%t err=%v", found, err)
	}
	var state string
	var released bool
	if err := db.Raw("SELECT state,worker_id IS NULL AND cancelled_at IS NOT NULL FROM runs WHERE id=?", runID).
		Row().Scan(&state, &released); err != nil || state != "CANCELLED" || !released {
		t.Fatalf("invalid cancellation state %s released=%t err=%v", state, released, err)
	}
	found, err = w.RunOnce(ctx, func(stepCtx context.Context, run worker.Claim) (string, error) {
		_, err := tasks.CancelRun(ctx, "00000000-0000-0000-0000-000000000003", "00000000-0000-0000-0000-000000000002", run.ID)
		if err != nil {
			return "", err
		}
		<-stepCtx.Done()
		return "", context.Canceled
	})
	if !found || !errors.Is(err, context.Canceled) {
		t.Fatalf("unknown stop was accepted: %v", err)
	}
	var count int
	if err := db.Raw("SELECT count(*) FROM audit_events WHERE event_type='RUN_CANCELLED'").Row().Scan(&count); err != nil || count != 1 {
		t.Fatalf("unexpected cancellation audit count %d err=%v", count, err)
	}
}
