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

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func main() {
	id := flag.String("worker-id", "", "unique worker instance identifier")
	once := flag.Bool("once", false, "attempt one claim, then exit")
	handoff := flag.Bool("handoff-only", false, "explicitly send claimed runs to NEEDS_HUMAN")
	flag.Parse()
	if !*handoff {
		slog.Error("no planner is wired; --handoff-only is required to consume runs")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *id, *once); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, id string, once bool) error {
	dsn := os.Getenv("DATABASE_URL")
	if id == "" || dsn == "" {
		return errors.New("worker requires --worker-id and DATABASE_URL")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return errors.New("could not initialize PostgreSQL pool")
	}
	defer pool.Close()
	w := worker.Worker{Store: postgres.Leases{Pool: pool}, ID: id, LeaseSeconds: 30, Heartbeat: 10 * time.Second}
	for {
		found, err := w.RunOnce(ctx, func(_ context.Context, run worker.Claim) (string, error) {
			slog.Info("run requires human handling", "run_id", run.ID, "state", run.State)
			return "NEEDS_HUMAN", nil
		})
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
