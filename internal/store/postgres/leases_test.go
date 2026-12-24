package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func TestWorkerPostgresLifecycle(t *testing.T) {
	dsn := os.Getenv("WORKER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a dedicated migrated and seeded PostgreSQL test schema")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("could not initialize test pool")
	}
	defer pool.Close()
	var schema string
	if err := pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil ||
		!strings.HasPrefix(schema, "m2_go_worker_check_") {
		t.Fatal("integration test requires a disposable m2_go_worker_check_* schema")
	}
	store := Leases{Pool: pool}
	w := worker.Worker{Store: store, ID: "worker-integration", LeaseSeconds: 3, Heartbeat: 250 * time.Millisecond}
	var claimed worker.Claim
	found, err := w.RunOnce(ctx, func(ctx context.Context, run worker.Claim) (string, error) {
		claimed = run
		var initial time.Time
		if err := pool.QueryRow(ctx, "SELECT lease_until FROM runs WHERE id=$1::text::uuid", run.ID).Scan(&initial); err != nil {
			return "", err
		}
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-ticker.C:
				var lease time.Time
				if err := pool.QueryRow(ctx, "SELECT lease_until FROM runs WHERE id=$1::text::uuid", run.ID).Scan(&lease); err != nil {
					return "", err
				}
				if lease.After(initial) {
					return "WAITING_PLAN_APPROVAL", nil
				}
			}
		}
	})
	if !found || err != nil {
		t.Fatalf("worker did not claim, renew and finish: found=%t err=%v", found, err)
	}
	if renewed, err := store.Renew(ctx, w.ID, claimed, 3); err != nil || renewed {
		t.Fatalf("released claim could still renew: renewed=%t err=%v", renewed, err)
	}
	found, err = w.RunOnce(ctx, func(ctx context.Context, run worker.Claim) (string, error) {
		// Simulate lease expiry without waiting, then wait for the worker heartbeat to notice.
		_, err := pool.Exec(ctx, "UPDATE runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1::text::uuid", run.ID)
		if err != nil {
			return "", err
		}
		<-ctx.Done()
		return "WAITING_PLAN_APPROVAL", nil
	})
	if !found || !errors.Is(err, worker.ErrLeaseLost) {
		t.Fatalf("expired worker wasn't fenced: found=%t err=%v", found, err)
	}
	var finished int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE event_type='RUN_STEP_FINISHED'").Scan(&finished); err != nil || finished != 1 {
		t.Fatalf("expected only one finished run: count=%d err=%v", finished, err)
	}
}
