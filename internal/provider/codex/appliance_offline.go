//go:build darwin || linux

package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex/offlinefixture"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

const (
	offlineVersion = "0.180.0"
	bridgeVersion  = "1"
	maxPrompt      = 32 << 10
)

// OfflineLimits are the sandbox limits covered by the conformance run.
func OfflineLimits() sandbox.Limits {
	return sandbox.Limits{CPUs: 2, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 45 * time.Second}
}

// OfflineRuntime runs the pinned Codex App Server against a synthetic model in
// the offline image. The executor must use the same image and OfflineLimits.
func OfflineRuntime(executor runner.SandboxExecutor, image string, role agent.Role, script offlinefixture.Script) runner.RuntimeRunner {
	observed := []agentruntime.Capability{agentruntime.TextToolDenial, agentruntime.ToolEvents, agentruntime.UsageReport}
	if role == agent.Developer {
		observed = []agentruntime.Capability{agentruntime.ScopedEdit, agentruntime.ExternalIsolation, agentruntime.ToolEvents, agentruntime.UsageReport}
	}
	return runner.RuntimeRunner{
		Executor: executor,
		Profile: agentruntime.Profile{ID: "codex-app-server-offline", Runtime: "codex", RuntimeVersion: offlineVersion,
			Transport: "app-server", AdapterVersion: bridgeVersion, ImageDigest: image, Backend: "docker",
			PolicyDigest: agentruntime.Digest(OfflineLimits()), Role: role,
			Model: agent.Model{ProviderID: "openai", ID: offlinefixture.Model}, Observed: observed},
		Command: func(a agentruntime.Attempt) ([]string, error) {
			if strings.TrimSpace(a.Prompt) == "" || len(a.Prompt) > maxPrompt {
				return nil, agentruntime.Fail(agentruntime.UnsupportedRuntime, "prompt is empty or too large")
			}
			raw, err := json.Marshal(script)
			if err != nil {
				return nil, err
			}
			return []string{"/opt/gao/codex-offline-fixture", "-script-base64", base64.StdEncoding.EncodeToString(raw), "--",
				"/opt/gao/agent-bridge", "-runtime", "codex-app-server", "-binary", "/opt/gao/codex/bin/codex", "-version", offlineVersion,
				"-role", string(role), "-model", offlinefixture.Model, "-timeout", "40s",
				"-prompt-base64", base64.StdEncoding.EncodeToString([]byte(a.Prompt))}, nil
		},
	}
}

// WriteFile returns a shell command that writes exact contents to a workspace path.
func WriteFile(name, contents string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }
	return "printf %s " + quote(contents) + " > " + quote(name)
}

// RunOfflineApplianceDeveloper produces the duplicate-credit candidate for the
// appliance. It checks scope only. The independent verifier decides whether the
// candidate is correct.
func RunOfflineApplianceDeveloper(ctx context.Context, executor runner.SandboxExecutor, image, id string) (string, error) {
	const target = "credit.go"
	script := offlinefixture.Script{Commands: []string{WriteFile(target, workflow.FixtureCandidate()[target])}}
	outcome, err := OfflineRuntime(executor, image, agent.Developer, script).Run(ctx, agentruntime.Attempt{
		ID: id, Prompt: "Fix the duplicate credit regression. Use only this synthetic fixture.",
		Files: workflow.LiveDeveloperBaseFiles(), Writable: []string{target}})
	if err != nil {
		return "", err
	}
	if len(outcome.Changes) != 1 || outcome.Changes[0].Deleted {
		return "", errors.New("offline Codex produced no candidate")
	}
	return string(outcome.Changes[0].Contents), nil
}
