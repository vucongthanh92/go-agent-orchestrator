package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

const runnerSocket = "unix:///run/gao-engine/docker.sock"

func runRecovery(ctx context.Context, root, image string, once bool) error {
	if os.Getenv("GAO_APPLIANCE_RUNNER_OPT_IN") != "true" {
		return errors.New("RunnerManager recovery requires explicit appliance opt-in")
	}
	if os.Getenv("DOCKER_HOST") != runnerSocket || os.Getenv("DOCKER_CONTEXT") != "" {
		return errors.New("RunnerManager requires the dedicated local Docker socket")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return errors.New("Docker client unavailable for the trusted worker")
	}
	manager, err := sandbox.New(root, docker, image, sandbox.DefaultLimits())
	if err != nil {
		return err
	}

	for {
		results, err := manager.RecoverPending(ctx)
		for _, result := range results {
			if result.Quarantined || !result.Stopped {
				slog.Warn("runner stop unconfirmed", "job_id", result.JobID)
			} else if result.Reason == "RESOURCE_CLEANUP_PENDING" {
				slog.Warn("runner stopped with cleanup pending", "job_id", result.JobID)
			} else {
				slog.Info("runner reconciled", "job_id", result.JobID)
			}
		}
		if once {
			return err
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("runner recovery incomplete; journal retained")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Second):
		}
	}
}
