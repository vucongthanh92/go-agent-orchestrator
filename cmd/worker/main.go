// Command worker runs the PostgreSQL-backed worker loop.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func main() {
	id := flag.String("worker-id", "", "unique worker instance identifier")
	once := flag.Bool("once", false, "attempt one claim, then exit")
	handoff := flag.Bool("handoff-only", false, "explicitly send claimed runs to NEEDS_HUMAN")
	fixture := flag.Bool("fixture-workflow", false, "run the deterministic duplicate-credit workflow with team quotas")
	flag.Parse()
	if *handoff == *fixture {
		slog.Error("select exactly one of --handoff-only or --fixture-workflow")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *id, *once, *fixture); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, id string, once bool, fixture bool) error {
	dsn := os.Getenv("DATABASE_URL")
	if id == "" || dsn == "" {
		return errors.New("worker requires --worker-id and DATABASE_URL")
	}
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer closeDB()
	if _, err := (postgres.Leases{DB: db}).QuarantineExpired(ctx); err != nil {
		return err
	}
	w := worker.Worker{Store: postgres.Leases{DB: db, EnforceQuota: fixture}, ID: id, LeaseSeconds: 30, Heartbeat: 10 * time.Second}
	var step worker.Step = func(_ context.Context, run worker.Claim) (string, error) {
		slog.Info("run requires human handling", "run_id", run.ID, "state", run.State)
		return "NEEDS_HUMAN", nil
	}
	if fixture {
		step = (postgres.FixturePipeline{DB: db, WorkerID: id}).Execute
	}
	for {
		found, err := w.RunOnce(ctx, step)
		if err != nil || once {
			return err
		}
		if !found {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
}
