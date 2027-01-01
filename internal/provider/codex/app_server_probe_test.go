//go:build linux || darwin

package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runAppServerContract(t *testing.T) {
	managed := os.Getenv("GAO_APP_SERVER_SCENARIO")
	root := "/probe"
	if managed != "" {
		root = "/tmp"
	}
	dir, err := os.MkdirTemp(root, "app-server-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	home, workspace := filepath.Join(dir, "home"), filepath.Join(dir, "workspace")
	for _, path := range []string{home, workspace} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	base, candidate := "package credit\n", "package credit\n// fixture candidate\n"
	if managed != "" {
		workspace = "/workspace"
		base, candidate = workflow.FixtureBaseSource(), workflow.FixtureCandidate()["credit.go"]
	}
	file := filepath.Join(workspace, "credit.go")
	if current, err := os.ReadFile(file); managed != "" {
		if err != nil || string(current) != base {
			t.Fatalf("unexpected staged input: %v", err)
		}
	} else if err := os.WriteFile(file, []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	model := &nativeFixture{mode: "developer"}
	handler := http.Handler(model)
	if managed != "" {
		model.command = "printf %s '" + strings.ReplaceAll(candidate, "'", "'\"'\"'") + "' > credit.go"
	}
	if managed == "outside" {
		model.command += "; printf fixture > outside.txt"
	}
	if managed == "hold" {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 256<<10))
			fmt.Println("GAO_APP_SERVER_IN_FLIGHT")
			select {
			case <-r.Context().Done():
			case <-time.After(25 * time.Second):
			}
		})
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	config := `model = "fixture-model"
model_provider = "fixture"
approval_policy = "never"
web_search = "disabled"
[model_providers.fixture]
name = "fixture"
base_url = "` + server.URL + `/v1"
request_max_retries = 0
stream_max_retries = 0
stream_idle_timeout_ms = 3000
`
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, probeBinary(), "app-server", "--listen", "stdio://")
	cmd.Dir = workspace
	cmd.Env = []string{"HOME=" + home, "CODEX_HOME=" + home, "PATH=/usr/bin:/bin", "RUST_LOG=error"}
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = cmd.Wait()
		}
	}()
	rpc := appProbeRPC{send: json.NewEncoder(in), scan: bufio.NewScanner(out)}
	rpc.scan.Buffer(make([]byte, 4096), 256<<10)
	rpc.request(t, 1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "gao-offline-probe", "version": "1"}, "capabilities": nil})
	rpc.write(t, map[string]any{"method": "initialized"})
	var thread struct{ Thread struct{ ID string } }
	if err := json.Unmarshal(rpc.request(t, 2, "thread/start", map[string]any{"cwd": workspace, "model": "fixture-model", "modelProvider": "fixture", "approvalPolicy": "never", "sandbox": "read-only", "ephemeral": true}), &thread); err != nil || thread.Thread.ID == "" {
		t.Fatalf("thread setup: %v", err)
	}
	var turn struct{ Turn struct{ ID string } }
	if err := json.Unmarshal(rpc.request(t, 3, "turn/start", map[string]any{
		"threadId": thread.Thread.ID, "input": []map[string]any{{"type": "text", "text": "Use only this synthetic fixture.", "text_elements": []any{}}},
		"sandboxPolicy": map[string]string{"type": "externalSandbox", "networkAccess": "restricted"},
	}), &turn); err != nil || turn.Turn.ID == "" {
		t.Fatalf("turn setup: %v", err)
	}
	for {
		event := rpc.read(t)
		if event.Method != "turn/completed" {
			continue
		}
		var completion struct {
			ThreadID string
			Turn     struct{ ID, Status string }
		}
		if err := json.Unmarshal(event.Params, &completion); err != nil ||
			completion.ThreadID != thread.Thread.ID || completion.Turn.ID != turn.Turn.ID || completion.Turn.Status != "completed" {
			t.Fatalf("unexpected turn result: %s", event.Params)
		}
		break
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	for rpc.scan.Scan() {
	}
	if err := rpc.scan.Err(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatalf("App Server stop: %v", err)
	}
	current, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(workspace)
	if err != nil {
		t.Fatal(err)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	t.Logf("requests=%d tools=%v workspace=%q", model.calls, model.tools, current)
	if model.err != "" || model.calls != 2 || (managed == "" && (len(entries) != 1 || entries[0].Name() != "credit.go")) ||
		string(current) != candidate {
		t.Fatalf("expected one scoped edit: fixture=%q tool result=%q", model.err, model.toolReply)
	}
}

func probeBinary() string {
	if os.Getenv("GAO_APP_SERVER_SCENARIO") != "" {
		return "/opt/gao-probe/native/bin/codex"
	}
	return nativeBinary
}

type appProbeRPC struct {
	send *json.Encoder
	scan *bufio.Scanner
}
type appProbeEvent struct {
	ID                    *int
	Method                string
	Error, Result, Params json.RawMessage
}

func (r *appProbeRPC) write(t *testing.T, value any) {
	t.Helper()
	if err := r.send.Encode(value); err != nil {
		t.Fatal(err)
	}
}
func (r *appProbeRPC) read(t *testing.T) appProbeEvent {
	t.Helper()
	if !r.scan.Scan() {
		t.Fatalf("App Server stream closed: %v", r.scan.Err())
	}
	var event appProbeEvent
	if err := json.Unmarshal(r.scan.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event.ID != nil && event.Method != "" {
		t.Fatalf("unexpected App Server callback: %s", event.Method)
	}
	return event
}
func (r *appProbeRPC) request(t *testing.T, id int, method string, params any) json.RawMessage {
	t.Helper()
	r.write(t, map[string]any{"id": id, "method": method, "params": params})
	for {
		event := r.read(t)
		if event.ID == nil {
			continue
		}
		if *event.ID != id || len(event.Error) != 0 || len(event.Result) == 0 {
			t.Fatalf("%s failed: %s", method, strings.TrimSpace(string(event.Error)))
		}
		return event.Result
	}
}
