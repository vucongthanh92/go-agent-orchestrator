// Command api serves the local PostgreSQL task intake API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/httpapi"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		return errors.New("invalid PostgreSQL configuration")
	}
	defer closeDB()
	var handler http.Handler
	if os.Getenv("API_AUTH_MODE") == "team" {
		handler = httpapi.NewTeam(db)
	} else {
		handler, err = httpapi.NewIntake(postgres.Tasks{DB: db},
			os.Getenv("API_PROJECT_ID"), os.Getenv("API_OWNER_ID"), os.Getenv("API_TOKEN"))
		if err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr: "127.0.0.1:8080", Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second,
	}
	shutdown := make(chan struct{})
	defer close(shutdown)
	go func() {
		select {
		case <-ctx.Done():
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := server.Shutdown(deadline); err != nil {
				_ = server.Close()
			}
		case <-shutdown:
		}
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
