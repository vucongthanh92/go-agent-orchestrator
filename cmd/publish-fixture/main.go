package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func main() {
	run := flag.String("run-id", "", "approved fixture run ID")
	repo := flag.String("repo", "", "authorized owner/repository")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if *run == "" || *repo == "" || os.Getenv("DATABASE_URL") == "" {
		slog.Error("run-id, repo and DATABASE_URL are required")
		os.Exit(2)
	}
	db, closeDB, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		slog.Error("database unavailable")
		os.Exit(1)
	}
	defer closeDB()
	binary, err := exec.LookPath("gh")
	if err != nil {
		slog.Error("GitHub CLI unavailable")
		os.Exit(1)
	}
	url, err := (postgres.Tasks{DB: db}).PublishFixture(ctx, *run, *repo, github.CLI{Binary: binary})
	if err != nil {
		slog.Error("publication stopped", "error", err)
		os.Exit(1)
	}
	slog.Info("draft pull request ready", "url", url)
}
