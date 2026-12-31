//go:build darwin || linux

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/modelchannel"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

const textEvents = `{"type":"thread.started","thread_id":"fixture-session"}
{"type":"turn.started"}
{"type":"item.completed","item":{"type":"agent_message","text":"proposed plan"}}
{"type":"turn.completed","usage":{"input_tokens":8,"output_tokens":3}}
`

const offlineToken = "fixture-codex-channel"

func codexFixture(t *testing.T, role agent.Role, output string) *modelchannel.Channel {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Header.Get("Authorization") != "Bearer "+offlineToken ||
			body["role"] != string(role) || body["model"] != "fixture-codex" || body["input"] != "synthetic prompt" {
			t.Error("unexpected Codex fixture request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(output))
	}))
	t.Cleanup(server.Close)
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	channel, err := modelchannel.OpenOffline(modelchannel.OfflineConfig{
		Root: root, Origin: server.URL, FixtureToken: offlineToken,
		Binding: modelchannel.Binding{RunID: "fixture-run", Role: role, ProfileID: "codex-primary", Model: agent.Model{ProviderID: "openai", ID: "fixture-codex"}},
		Limits:  modelchannel.Limits{Calls: 2, RequestBytes: 64 << 10, ResponseBytes: 64 << 10, Duration: time.Minute},
	})
	if err != nil {
		t.Fatal(err)
	}
	return channel
}

func TestOfflineCodexText(t *testing.T) {
	for _, scenario := range []struct {
		name, reply string
		success     bool
	}{
		{"valid", textEvents, true},
		{"shell tool", strings.Replace(textEvents, "agent_message", "command_execution", 1), false},
		{"file mutation", strings.Replace(textEvents, "agent_message", "file_change", 1), false},
		{"missing terminal", strings.Split(textEvents, "{\"type\":\"turn.completed\"")[0], false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			channel := codexFixture(t, agent.Planner, scenario.reply)
			text := OfflineText{Channel: channel}
			profile := agent.Profile{ID: channel.Binding().ProfileID, Model: channel.Binding().Model}
			wrong := profile
			wrong.Model.ID = "wrong"
			if _, err := text.GenerateRole(t.Context(), agent.Planner, wrong, "synthetic prompt", nil); !errors.Is(err, modelchannel.ErrBinding) {
				t.Fatal(err)
			}
			if _, err := text.GenerateRole(t.Context(), agent.Reviewer, profile, "synthetic prompt", nil); !errors.Is(err, modelchannel.ErrBinding) {
				t.Fatal("planner grant used by reviewer", err)
			}
			result, err := text.GenerateRole(t.Context(), agent.Planner, profile, "synthetic prompt", nil)
			if scenario.success {
				if err != nil || !result.Stopped || result.Text != "proposed plan" || result.SessionID != "fixture-session" ||
					string(result.ReportedUsage) != `{"input_tokens":8,"output_tokens":3}` {
					t.Fatalf("unexpected text result: %+v %v", result, err)
				}
				return
			}
			if err == nil || result.Text != "" {
				t.Fatalf("malformed or tool-bearing text accepted: %+v", result)
			}
			if _, err := text.GenerateRole(t.Context(), agent.Planner, profile, "synthetic prompt", nil); !errors.Is(err, modelchannel.ErrLimit) {
				t.Fatal("text contract failure did not pause", err)
			}
		})
	}
	channel := codexFixture(t, agent.Developer, textEvents)
	if _, err := (OfflineText{Channel: channel}).GenerateRole(t.Context(), agent.Developer, agent.Profile{ID: channel.Binding().ProfileID, Model: channel.Binding().Model}, "synthetic prompt", nil); !errors.Is(err, modelchannel.ErrBinding) {
		t.Fatal("developer grant used for text", err)
	}
	// Native Codex remains unavailable before any executable is consulted.
	if err := (cli.Native{Binary: filepath.Join(t.TempDir(), "unused-codex"), Root: t.TempDir(), Version: InstalledVersion, Contract: New(nil, InstalledVersion).Contract}).Preflight(t.Context(),
		cli.Requirement{Runtime: "codex", Version: InstalledVersion, TextOnly: true, IsolatedCredentials: true}); !errors.Is(err, cli.ErrUnavailable) {
		t.Fatal("native Codex unexpectedly available", err)
	}
}

type sandboxFixture func(context.Context, sandbox.Job) (sandbox.Result, error)

func (f sandboxFixture) Run(ctx context.Context, j sandbox.Job) (sandbox.Result, error) {
	return f(ctx, j)
}

func selectedCodex(channel *modelchannel.Channel) agent.AssignedAgent {
	b := channel.Binding()
	return agent.AssignedAgent{Runtime: "codex", ProfileID: b.ProfileID, Model: b.Model}
}
func candidateJSON(t *testing.T, source string) string {
	t.Helper()
	data, err := json.Marshal(map[string]string{"source": source})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestOfflineCodexDeveloper(t *testing.T) {
	for _, scenario := range []string{"valid", "frozen-test edit", "extra file", "unknown stop", "invalid model output"} {
		t.Run(scenario, func(t *testing.T) {
			reply := candidateJSON(t, "candidate source")
			if scenario == "invalid model output" {
				reply = `{"source":"candidate source","shell":"command"}`
			}
			channel := codexFixture(t, agent.Developer, reply)
			calls := 0
			files := map[string][]byte{"credit.go": []byte("base source"), "credit_test.go": []byte("frozen tests")}
			dev := OfflineDeveloper{Channel: channel, Files: files, Executor: sandboxFixture(func(_ context.Context, job sandbox.Job) (sandbox.Result, error) {
				calls++
				if !reflect.DeepEqual(job.Argv, []string{"/bin/cp", "/workspace/task-prompt.txt", "/workspace/credit.go"}) ||
					!strings.HasPrefix(job.ID, "codex-dev-") || string(job.Files["task-prompt.txt"]) != "candidate source" || len(job.Files) != 3 {
					t.Fatalf("unexpected sandbox input: %+v", job)
				}
				if scenario == "unknown stop" {
					return sandbox.Result{Quarantined: true}, sandbox.ErrStopUnconfirmed
				}
				exported := make(map[string][]byte, len(job.Files))
				for path, data := range job.Files {
					exported[path] = data
				}
				exported["credit.go"] = job.Files["task-prompt.txt"]
				if scenario == "frozen-test edit" {
					exported["credit_test.go"] = []byte("changed tests")
				}
				if scenario == "extra file" {
					exported["generated.go"] = []byte("extra file")
				}
				return sandbox.Result{JobID: job.ID, Files: exported, Stopped: true}, nil
			})}
			result, err := dev.Develop(t.Context(), selectedCodex(channel), "synthetic prompt")
			switch scenario {
			case "valid":
				if err != nil || !result.Stopped || result.Text != reply {
					t.Fatalf("expected bounded candidate: %+v %v", result, err)
				}
			case "unknown stop":
				if !errors.Is(err, sandbox.ErrStopUnconfirmed) || result.Stopped || result.Text != "" {
					t.Fatalf("expected quarantine: %+v %v", result, err)
				}
			default:
				if err == nil || result.Text != "" {
					t.Fatal("accepted invalid candidate")
				}
			}
			if scenario == "invalid model output" && calls != 0 || scenario != "invalid model output" && calls != 1 {
				t.Fatal("unexpected sandbox call count", calls)
			}
			if string(files["credit.go"]) != "base source" || string(files["credit_test.go"]) != "frozen tests" {
				t.Fatal("input mutated")
			}
		})
	}
}

func TestDockerOfflineCodexContract(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires a cached pinned Go verifier image")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	manager, err := sandbox.New(filepath.Join(t.TempDir(), "runner"), docker, image, sandbox.Limits{
		ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	verify := workflow.SandboxVerifier{Manager: manager}
	base, err := verify.Check(ctx, "base", workflow.FixtureBaseSource())
	if err != nil || !base.Stopped || !base.Regression {
		t.Fatalf("base regression not proven: %+v %v", base, err)
	}
	channel := codexFixture(t, agent.Developer, candidateJSON(t, workflow.FixtureCandidate()["credit.go"]))
	result, err := (OfflineDeveloper{Channel: channel, Executor: manager, Files: workflow.LiveDeveloperBaseFiles()}).Develop(ctx, selectedCodex(channel), "synthetic prompt")
	if err != nil || !result.Stopped {
		t.Fatalf("developer did not return a stopped candidate: %v", err)
	}
	var proposal map[string]string
	if err := json.Unmarshal([]byte(result.Text), &proposal); err != nil {
		t.Fatal(err)
	}
	check, err := verify.Check(ctx, "candidate", proposal["source"])
	if err != nil || !check.Stopped || !check.Passed {
		t.Fatalf("independent verification failed: %+v %v", check, err)
	}
}
