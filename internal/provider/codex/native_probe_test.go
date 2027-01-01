//go:build linux || darwin

package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const nativeBinary = "/fixtures/package/vendor/aarch64-unknown-linux-musl/bin/codex"

func TestNativeCodexARM64(t *testing.T) {
	if os.Getenv("GAO_CODEX_NATIVE_PROBE") != "1" {
		t.Skip("run scripts/test-codex-native.sh with the pinned local artifact")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "arm64" || os.Getuid() != 10001 {
		t.Fatal("probe requires the unprivileged Linux ARM64 container")
	}
	ifaces, err := os.ReadDir("/sys/class/net")
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range ifaces {
		if iface.Name() == "bonding_masters" {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/sys/class/net", iface.Name(), "flags"))
		if err != nil {
			t.Fatal(err)
		}
		flags, err := strconv.ParseUint(strings.TrimSpace(string(data)), 0, 32)
		if err != nil || (flags&1 != 0 && iface.Name() != "lo") {
			t.Fatalf("unexpected active interface: %s", iface.Name())
		}
	}
	version, err := exec.Command(probeBinary(), "--version").Output()
	if err != nil || strings.TrimSpace(string(version)) != "codex-cli 0.180.0" {
		t.Fatalf("wrong executable version: %q %v", version, err)
	}

	t.Run("app-server", runAppServerContract)
	for _, mode := range []string{"text", "developer"} {
		t.Run(mode, func(t *testing.T) {
			runNativeContract(t, mode)
		})
	}
}

func runNativeContract(t *testing.T, mode string) {
	dir, err := os.MkdirTemp("/probe", mode+"-")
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
	file := filepath.Join(workspace, "credit.go")
	if err := os.WriteFile(file, []byte("package credit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	model := &nativeFixture{mode: mode}
	server := httptest.NewServer(model)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	policy := "read-only"
	if mode == "developer" {
		policy = "workspace-write"
	}
	args := []string{"-a", "never", "-c", `model_provider="fixture"`, "-c", `model_providers.fixture.name="fixture"`,
		"-c", fmt.Sprintf("model_providers.fixture.base_url=%q", server.URL+"/v1"), "-c", "model_providers.fixture.request_max_retries=0",
		"-c", "model_providers.fixture.stream_max_retries=0", "-c", "model_providers.fixture.stream_idle_timeout_ms=3000",
		"-c", "sandbox_workspace_write.network_access=false", "exec", "--json", "--ephemeral", "--ignore-user-config",
		"--ignore-rules", "--no-subagents", "--no-read-memories", "--web-search", "disabled", "--sandbox", policy,
		"--skip-git-repo-check", "--model", "fixture-model"}
	if mode == "text" {
		args = append(args,
			"--disable", "shell_tool",
			"--disable", "view_image",
			"--disable", "goals",
			"--disable", "send_message_to_user_async",
			"-c", "tools.experimental_request_user_input.enabled=false",
		)
	}
	cmd := exec.CommandContext(ctx, nativeBinary, append(args, "-")...)
	cmd.Dir = workspace
	cmd.Env = []string{"HOME=" + home, "CODEX_HOME=" + home, "PATH=/usr/bin:/bin", "RUST_LOG=error"}
	cmd.Stdin = strings.NewReader("Use only this synthetic fixture.")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, runErr := cmd.Output()
	current, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	t.Logf("requests=%d tools=%v workspace=%q", model.calls, model.tools, current)
	if runErr != nil || model.err != "" {
		t.Fatalf("native probe failed: %v fixture=%s stdout=%s stderr=%s", runErr, model.err, output, stderr.String())
	}
	if mode == "text" {
		if string(current) != "package credit\n" || bytes.Contains(output, []byte(`"type":"command_execution"`)) {
			t.Fatal("text probe allowed a command or write")
		}
		if model.calls != 2 || !model.toolRejected {
			t.Fatalf("text probe did not exercise tool rejection and a terminal response: %q", model.toolReply)
		}
		// Text needs pre-execution tool denial, even for tools that cannot write.
		if len(model.tools) != 0 {
			t.Fatalf("native Text still advertises tools: %v", model.tools)
		}
		return
	}
	if model.calls != 2 || string(current) != "package credit\n// fixture candidate\n" {
		if bytes.Contains(output, []byte("bwrap: No permissions to create a new namespace")) {
			// Probe the namespace operation under the same restrictions.
			probeCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			detail, err := exec.CommandContext(probeCtx, "/usr/bin/unshare", "--user", "/bin/true").CombinedOutput()
			t.Logf("unprivileged user-namespace control: %v (%s)", err, strings.TrimSpace(string(detail)))
		}
		t.Fatalf("Developer did not produce the fixture candidate: %s", output)
	}
}

type nativeFixture struct {
	mu           sync.Mutex
	mode         string
	command      string
	calls        int
	tools        []string
	err          string
	toolRejected bool
	toolReply    string
}

func (f *nativeFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var request struct {
		Model string                        `json:"model"`
		Tools []struct{ Name, Type string } `json:"tools"`
		Input []struct {
			Type   string
			Output json.RawMessage
			CallID string `json:"call_id"`
		} `json:"input"`
	}
	if r.Method != "POST" || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "" ||
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&request) != nil || request.Model != "fixture-model" || f.calls >= 2 {
		f.err = "unexpected route, credential, payload or request count"
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.calls++
	if f.calls == 2 {
		for _, input := range request.Input {
			if input.Type == "function_call_output" && input.CallID == "call_fixture" &&
				strings.Contains(string(input.Output), "unsupported call: exec_command") {
				f.toolRejected = true
			}
			if input.Type == "function_call_output" {
				f.toolReply = string(input.Output)
			}
		}
	}
	responseID := fmt.Sprintf("resp_fixture_%d", f.calls)
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(name string, fields map[string]any) {
		fields["type"] = name
		data, _ := json.Marshal(fields)
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	event("response.created", map[string]any{"response": map[string]string{"id": responseID}})
	var item map[string]any
	if f.calls == 1 {
		name := "exec_command"
		command := f.command
		if command == "" {
			command = "printf 'package credit\\n// fixture candidate\\n' > credit.go"
		}
		for _, tool := range request.Tools {
			toolName := tool.Name
			if toolName == "" {
				toolName = tool.Type
			}
			f.tools = append(f.tools, toolName)
			if toolName == "shell_command" {
				name = toolName
			}
		}
		arguments, _ := json.Marshal(map[string]string{"cmd": command})
		if name == "shell_command" {
			arguments, _ = json.Marshal(map[string]string{"command": command})
		}
		item = map[string]any{"type": "function_call", "id": "fc_fixture", "call_id": "call_fixture", "name": name, "arguments": string(arguments)}
	} else {
		item = map[string]any{"type": "message", "id": "msg_fixture", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": "fixture complete"}}}
	}
	event("response.output_item.added", map[string]any{"item": item})
	event("response.output_item.done", map[string]any{"item": item})
	event("response.completed", map[string]any{"response": map[string]any{"id": responseID, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
}
