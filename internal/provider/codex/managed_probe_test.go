//go:build linux || darwin

package codex

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

const appServerInFlight = "GAO_APP_SERVER_IN_FLIGHT"

func TestManagedAppServer(t *testing.T) {
	image := os.Getenv("GAO_MANAGED_PROBE_IMAGE")
	if image == "" {
		t.Skip("requires managed Codex probe image")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	limits := sandbox.Limits{CPUs: 2, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 45 * time.Second}
	open := func(root string) *sandbox.Manager {
		t.Helper()
		manager, err := sandbox.New(root, docker, image, limits)
		if err != nil {
			t.Fatal(err)
		}
		return manager
	}
	job := func(id, mode string) sandbox.Job {
		return sandbox.Job{ID: id, Files: workflow.LiveDeveloperBaseFiles(), Argv: []string{
			"/usr/bin/env", "GAO_CODEX_NATIVE_PROBE=1", "GAO_APP_SERVER_SCENARIO=" + mode,
			"/opt/gao-probe/native.test", "-test.run", "^TestNativeCodexARM64$/^app-server$", "-test.v", "-test.timeout", "40s",
		}}
	}
	if root := os.Getenv("GAO_PROBE_RESTART_JOURNAL"); root != "" {
		j := job(os.Getenv("GAO_PROBE_RESTART_JOB"), "hold")
		j.OnOutput = func(data []byte) { _, _ = os.Stdout.Write(data) }
		if _, err := open(root).Run(t.Context(), j); err != nil {
			t.Fatal(err)
		}
		t.Fatal("restart fixture unexpectedly completed")
	}
	id := fmt.Sprintf("appserver-%d", time.Now().UnixNano())
	manager := open(filepath.Join(t.TempDir(), "manager"))
	verifyImage := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	verifierManager, err := sandbox.New(filepath.Join(t.TempDir(), "verifier"), docker, verifyImage, sandbox.Limits{
		ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	verifier := workflow.SandboxVerifier{Manager: verifierManager}
	t.Run("frozen base and candidate", func(t *testing.T) {
		base, err := verifier.Check(t.Context(), "base", workflow.FixtureBaseSource())
		if err != nil || !base.Stopped || !base.Regression {
			t.Fatalf("base proof: %+v %v", base, err)
		}
		j := job(id+"-good", "good")
		result, err := manager.Run(t.Context(), j)
		if err != nil || !result.Stopped || result.Quarantined || !scopedAppServerFiles(j.Files, result.Files) {
			t.Fatalf("scoped candidate rejected: %v %s", err, result.Stdout)
		}
		candidate, err := verifier.Check(t.Context(), "candidate", string(result.Files["credit.go"]))
		if err != nil || !candidate.Stopped || !candidate.Passed {
			t.Fatalf("candidate proof: %+v %v", candidate, err)
		}
	})
	t.Run("outside edit rejected", func(t *testing.T) {
		j := job(id+"-outside", "outside")
		result, err := manager.Run(t.Context(), j)
		if err != nil || !result.Stopped || string(result.Files["outside.txt"]) != "fixture" || scopedAppServerFiles(j.Files, result.Files) {
			t.Fatalf("out-of-scope control: %v %s", err, result.Stdout)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		j := job(id+"-cancel", "hold")
		var output strings.Builder
		j.OnOutput = func(data []byte) {
			output.Write(data)
			if strings.Contains(output.String(), appServerInFlight) {
				cancel()
			}
		}
		result, err := manager.Run(ctx, j)
		if !errors.Is(err, context.Canceled) || !result.Stopped || result.Quarantined || result.Files != nil ||
			!strings.Contains(output.String(), appServerInFlight) {
			t.Fatalf("cancel without stop proof: %v %+v", err, result)
		}
		assertAppServerRemoved(t, docker, j.ID)
	})
	t.Run("restart", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "crash")
		j := job(id+"-restart", "hold")
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		process := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestManagedAppServer$", "-test.v")
		process.Env = append(os.Environ(), "GAO_PROBE_RESTART_JOURNAL="+root, "GAO_PROBE_RESTART_JOB="+j.ID)
		out, err := process.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		process.Stderr = io.Discard
		if err := process.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = process.Process.Kill()
			_ = process.Wait()
			cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			_, _ = open(root).Reconcile(cleanup, j.ID)
		}()
		scan := bufio.NewScanner(out)
		var log strings.Builder
		for scan.Scan() {
			log.WriteString(scan.Text() + "\n")
			if strings.Contains(scan.Text(), appServerInFlight) {
				break
			}
		}
		if !strings.Contains(log.String(), appServerInFlight) {
			t.Fatalf("no in-flight request: %s %v", log.String(), scan.Err())
		}
		if err := process.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		if err := process.Wait(); err == nil {
			t.Fatal("manager did not crash")
		}
		live, err := exec.CommandContext(t.Context(), docker, "inspect", "--format", "{{.State.Running}}", "gao-"+j.ID).Output()
		if err != nil || strings.TrimSpace(string(live)) != "true" {
			t.Fatalf("missing orphan workload %q %v", live, err)
		}
		restarted := open(root)
		recovered, err := restarted.RecoverPending(t.Context())
		if err != nil || len(recovered) != 1 || recovered[0].JobID != j.ID || !recovered[0].Stopped || recovered[0].Quarantined {
			t.Fatalf("restart stop proof: %+v %v", recovered, err)
		}
		assertAppServerRemoved(t, docker, j.ID)
		if _, err := restarted.Run(t.Context(), j); !errors.Is(err, sandbox.ErrAlreadySubmitted) {
			t.Fatalf("restart replayed job: %v", err)
		}
	})
}

func scopedAppServerFiles(base, candidate map[string][]byte) bool {
	return len(candidate) == len(base) &&
		string(candidate["go.mod"]) == string(base["go.mod"]) &&
		string(candidate["credit.go"]) == workflow.FixtureCandidate()["credit.go"]
}

func assertAppServerRemoved(t *testing.T, docker, id string) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), docker, "container", "inspect", "gao-"+id).CombinedOutput()
	if err == nil || !strings.Contains(strings.ToLower(string(out)), "no such") {
		t.Fatalf("container removal not independently confirmed: %s %v", out, err)
	}
}
