//go:build darwin || linux

package runner_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/opencode"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func TestWorkerOpenCodeCancellation(t *testing.T) {
	dsn := os.Getenv("RUNTIME_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable agent_orchestrator_test_runtime_* schema")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_runtime_") {
		t.Fatal("unexpected test schema")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "controlled-opencode")
	body := "#!/bin/sh\n(sleep 5; printf late > late-write) &\nprintf '%s\\n' '{\"type\":\"step_start\",\"sessionID\":\"fixture\"}'\nwait\n"
	if err := os.WriteFile(binary, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	model := "fixture/model"
	env := []string{"PATH=/bin:/usr/bin"}
	if live := os.Getenv("RUNTIME_TEST_OPENCODE_BINARY"); live != "" {
		binary = live
		model = os.Getenv("RUNTIME_TEST_MODEL")
		if model == "" {
			t.Fatal("live test requires RUNTIME_TEST_MODEL")
		}
		env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
		config := `{"permissions":[{"action":"*","resource":"*","effect":"deny"}]}`
		if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store := postgres.Leases{DB: db}
	tasks := postgres.Tasks{DB: db}
	w := worker.Worker{Store: store, ID: "runtime-test", LeaseSeconds: 3, Heartbeat: 100 * time.Millisecond}
	var runID string
	var requestErr error
	found, err := w.RunOnce(ctx, func(stepCtx context.Context, claim worker.Claim) (string, error) {
		runID = claim.ID
		step := runner.OpenCodeStep{Binary: binary, Workspace: dir, Model: model, Prompt: "Return only SMOKE_OK. Do not use any tools.",
			Env: env, OnEvent: func(event opencode.Event) {
				if event.Type == "step_start" {
					_, requestErr = tasks.CancelRun(ctx, "00000000-0000-0000-0000-000000000003", "00000000-0000-0000-0000-000000000002", claim.ID)
				}
			}}
		return step.Execute(stepCtx, claim)
	})
	if !found || err != nil || requestErr != nil {
		t.Fatalf("worker cancellation failed: found=%t err=%v request=%v", found, err, requestErr)
	}
	var state string
	var released bool
	if err := db.Raw("SELECT state,worker_id IS NULL AND cancelled_at IS NOT NULL FROM runs WHERE id=?", runID).Row().Scan(&state, &released); err != nil || state != "CANCELLED" || !released {
		t.Fatalf("state=%s released=%t err=%v", state, released, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "late-write")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected post-cancel write: %v", err)
	}
}
