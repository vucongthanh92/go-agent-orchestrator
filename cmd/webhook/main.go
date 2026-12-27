// Command webhook serves only signed external work intake behind a TLS proxy.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/httpapi"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func main() {
	config := flag.String("config", "", "absolute private source configuration file")
	listen := flag.String("listen", "127.0.0.1:8082", "webhook-only upstream listener; TLS belongs to the ingress proxy")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *config, *listen); err != nil {
		slog.Error("webhook listener stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, config, listen string) error {
	sources, err := inbox.LoadSources(config)
	if err != nil {
		return errors.New("invalid private webhook configuration")
	}
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL required")
	}
	db, closeDB, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("database unavailable")
	}
	defer closeDB()
	store := postgres.Incoming{DB: db}
	handler, err := httpapi.NewIngress(store, sources)
	if err != nil {
		return errors.New("invalid source isolation configuration")
	}
	for _, source := range sources {
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = store.RegisterSource(check, source)
		cancel()
		if err != nil {
			return errors.New("source registration rejected; check migrations and project-lead scope")
		}
	}
	server := &http.Server{Addr: listen, Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if server.Shutdown(deadline) != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
