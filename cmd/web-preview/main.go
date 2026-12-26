// Command web-preview serves the embedded read-only frontend without a database.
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

	"github.com/vucongthanh92/go-agent-orchestrator/internal/webui"
	webassets "github.com/vucongthanh92/go-agent-orchestrator/web"
)

func run(ctx context.Context) error {
	assets, err := webassets.Files()
	if err != nil {
		return err
	}
	handler, err := webui.New(http.NotFoundHandler(), assets)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: "127.0.0.1:8081", Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			deadline, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = server.Shutdown(deadline)
		case <-done:
		}
	}()
	slog.Info("read-only web preview", "address", "http://127.0.0.1:8081", "api_connected", false)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("preview stopped", "error", err)
		os.Exit(1)
	}
}
