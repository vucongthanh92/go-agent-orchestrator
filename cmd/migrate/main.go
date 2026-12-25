// Command migrate applies pending application migrations once.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func main() {
	if os.Getenv("DATABASE_URL") == "" {
		slog.Error("DATABASE_URL is required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, closeDB, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("database unavailable")
		os.Exit(1)
	}
	defer closeDB()
	applied, err := postgres.Migrate(ctx, db, postgres.ApplicationSchema)
	if err != nil {
		slog.Error("migration failed; transaction rolled back", "error", err)
		os.Exit(1)
	}
	slog.Info("database ready", "schema", postgres.ApplicationSchema, "applied", len(applied))
}
