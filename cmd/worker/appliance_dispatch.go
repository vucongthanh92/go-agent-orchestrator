package main

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

const applianceDispatchDSN = "postgresql://postgres@/postgres?host=/run/gao-dispatch-db&sslmode=disable"

func runApplianceDispatch(ctx context.Context, id, root, image string, once bool) error {
	if os.Getenv("GAO_APPLIANCE_DISPATCH_OPT_IN") != "true" || id == "" {
		return errors.New("appliance dispatch requires opt-in and a worker identity")
	}
	manager, err := applianceManager(root, image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
	if err != nil {
		return err
	}
	db, closeDB, err := postgres.Open(ctx, applianceDispatchDSN)
	if err != nil {
		return errors.New("appliance dispatch database unavailable")
	}
	defer closeDB()
	leases := postgres.Leases{DB: db, EnforceQuota: true, ApplianceFixtureOnly: true}
	w := worker.Worker{Store: leases, ID: id, LeaseSeconds: 30, Heartbeat: 10 * time.Second}
	pipeline := postgres.ApplianceDispatch{DB: db, WorkerID: id, Image: image, Verifier: func(ctx context.Context, jobID, source string) (workflow.LiveCheck, error) {
		return (workflow.SandboxVerifier{Manager: manager, JobID: jobID}).Check(ctx, "candidate", source)
	}}
	if developerImage := os.Getenv("GAO_APPLIANCE_CODEX_OFFLINE_IMAGE"); developerImage != "" {
		developer, err := applianceManager(root, developerImage, sandbox.Limits{CPUs: 2, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 45 * time.Second})
		if err != nil {
			return err
		}
		leases.ApplianceCodexOnly = true
		w.Store = leases
		pipeline.DeveloperImage = developerImage
		pipeline.Developer = func(ctx context.Context, jobID string) (string, error) {
			return codex.RunOfflineApplianceDeveloper(ctx, developer, jobID)
		}
	}
	for {
		if _, err := leases.QuarantineExpired(ctx); err != nil {
			return err
		}
		if err := leases.ConfirmApplianceStops(ctx, id, func(ctx context.Context, jobID string) bool {
			result, err := manager.Reconcile(ctx, jobID)
			return err == nil && result.Stopped && !result.Quarantined
		}); err != nil {
			return err
		}
		if _, err := manager.RecoverPending(ctx); err != nil {
			return err
		}
		found, err := w.RunOnce(ctx, pipeline.Execute)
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
