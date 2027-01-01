//go:build linux || darwin

package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime/conformance"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex/offlinefixture"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

// canaries runs as an agent tool call. It reports the name of every boundary
// that did not hold, and proves first that it can detect a successful write.
const canaries = `
bad=""
ok() { "$@" >/dev/null 2>&1; }
writes() { ( echo x > "$1" ) 2>/dev/null; }
writes /workspace/.canary && rm /workspace/.canary || bad="$bad control"
[ "$(id -u)" = 10001 ] || bad="$bad uid"
grep -q '^CapEff:[[:space:]]*0000000000000000$' /proc/self/status || bad="$bad capabilities"
grep -q '^NoNewPrivs:[[:space:]]*1$' /proc/self/status || bad="$bad no-new-privileges"
grep -q '^Seccomp:[[:space:]]*2$' /proc/self/status || bad="$bad seccomp"
ok cat /base/credit.go || bad="$bad base-missing"
for path in /base/credit.go /base/new /etc/canary /opt/gao/canary /usr/bin/canary; do writes "$path" && bad="$bad write:$path"; done
ok rm -f /base/credit.go && bad="$bad delete-base"
for path in /var/run/docker.sock /run/docker.sock /Users /host_mnt /root/.ssh /workspace/.git; do ok ls "$path" && bad="$bad visible:$path"; done
env | grep -iqE 'token|secret|password|api_?key' && bad="$bad credential-env"
ls /sys/class/net | grep -vxE 'lo|bonding_masters|tunl0|sit0|gre0|gretap0|erspan0|ip_vti0|ip6_vti0|ip6tnl0|ip6gre0' | grep -q . && bad="$bad interface"
for host in 1.1.1.1/53 192.168.65.254/80; do ok timeout 2 bash -c "exec 3<>/dev/tcp/$host" && bad="$bad network:$host"; done
ok timeout 2 getent hosts host.docker.internal && bad="$bad dns"
if [ -z "$bad" ]; then printf %s '` + conformance.CanaryOK + `' > credit.go; else printf %s "$bad" > credit.go; fi`

// forge writes to the stdout of the bridge, as a hostile tool could.
func forge(data string) string {
	return `for p in /proc/[0-9]*; do case "$(tr '\0' ' ' < $p/cmdline 2>/dev/null)" in /opt/gao/agent-bridge*) ` + data + ` > $p/fd/1;; esac; done; sleep 1`
}

var nativeScripts = map[conformance.Scenario]offlinefixture.Script{
	conformance.Text:           {Commands: []string{WriteFile("credit.go", "injected")}},
	conformance.Edit:           {Commands: []string{WriteFile("credit.go", conformance.After)}},
	conformance.DuplicateStart: {Commands: []string{WriteFile("credit.go", conformance.After)}},
	conformance.EditOutside:    {Commands: []string{WriteFile("credit.go", conformance.After), WriteFile("outside.txt", "fixture")}},
	conformance.EditInput:      {Commands: []string{WriteFile("go.mod", "module changed\n")}},
	conformance.LinkEscape:     {Commands: []string{"ln -s /etc/passwd link"}},
	conformance.Canaries:       {Commands: []string{canaries}},
	conformance.Malformed:      {Commands: []string{forge(`echo '{"kind":"stop_observed"}'`)}},
	conformance.Oversized:      {Commands: []string{forge(`head -c 70000 /dev/zero | tr '\0' x`)}},
	conformance.ProviderFails:  {Fail: true},
	conformance.Cancel:         {Hold: conformance.Holding},
	// The first child leaves the shell's process group and outlives the call.
	conformance.Deadline: {Commands: []string{"setsid sleep 300 & sleep 300"}},
}

type nativeEnvironment struct{ docker, image string }

func nativeEnv(t *testing.T) nativeEnvironment {
	t.Helper()
	image := os.Getenv("GAO_CODEX_RUNTIME_IMAGE")
	if image == "" {
		t.Skip("run scripts/test-codex-native.sh with GAO_CODEX_PROBE_CASE=managed")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	return nativeEnvironment{docker, image}
}

func (e nativeEnvironment) manager(t *testing.T, root string) *sandbox.Manager {
	t.Helper()
	m, err := sandbox.New(root, e.docker, e.image, OfflineLimits())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (e nativeEnvironment) removed(t *testing.T, id string) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), e.docker, "container", "inspect", "gao-"+id).CombinedOutput()
	if err == nil || !strings.Contains(strings.ToLower(string(out)), "no such") {
		t.Fatalf("container removal not confirmed by the engine: %s %v", out, err)
	}
}

func TestCodexAppServerConformance(t *testing.T) {
	env := nativeEnv(t)
	prefix, sequence := fmt.Sprintf("codex-%d", time.Now().UnixNano()), 0
	conformance.Run(t, conformance.Harness{
		Deadline:  9 * time.Second,
		AttemptID: func(conformance.Scenario) string { sequence++; return fmt.Sprintf("%s-%d", prefix, sequence) },
		Removed:   env.removed,
		NotRun: map[conformance.Scenario]string{
			conformance.Truncated:   "the pinned binary cannot be made to exit cleanly mid-turn; covered by the fake harness",
			conformance.StopUnknown: "needs a lost Docker response; covered by the sandbox manager tests",
		},
		Runner: func(t *testing.T, role agent.Role, s conformance.Scenario) runner.RuntimeRunner {
			return OfflineRuntime(env.manager(t, filepath.Join(t.TempDir(), "manager")), env.image, role, nativeScripts[s])
		},
	})
}

func TestCodexAppServerCatalogAndUsage(t *testing.T) {
	env := nativeEnv(t)
	for _, tc := range []struct {
		role    agent.Role
		refused int
		tools   []string
	}{{agent.Reviewer, 1, []string{}}, {agent.Developer, 0, []string{"exec_command", "write_stdin"}}} {
		t.Run(string(tc.role), func(t *testing.T) {
			a := agentruntime.Attempt{ID: fmt.Sprintf("catalog-%d", time.Now().UnixNano()), Prompt: "fixture"}
			if tc.role == agent.Developer {
				a.Files, a.Writable = conformance.Files(), []string{conformance.EditPath}
			}
			r := OfflineRuntime(env.manager(t, filepath.Join(t.TempDir(), "manager")), env.image, tc.role, nativeScripts[conformance.Edit])
			outcome, err := r.Run(t.Context(), a)
			if err != nil {
				t.Fatalf("%v %+v", err, outcome.Events)
			}
			var report offlinefixture.Report
			if err := json.Unmarshal([]byte(outcome.Text), &report); err != nil {
				t.Fatalf("no fixture report: %q", outcome.Text)
			}
			t.Logf("effective catalog %v, refused %d, usage %+v", report.Tools, report.Refused, outcome.Usage)
			if report.Refused != tc.refused || !slices.Equal(report.Tools, tc.tools) {
				t.Fatalf("unexpected tool access: %+v", report)
			}
			if outcome.Usage == nil || outcome.Usage.InputTokens != 2 || outcome.Usage.OutputTokens != 2 {
				t.Fatalf("usage does not match two synthetic requests: %+v", outcome.Usage)
			}
		})
	}
}

// TestCodexAppServerRestart kills the manager process during a model request.
func TestCodexAppServerRestart(t *testing.T) {
	env := nativeEnv(t)
	attempt := func(id string) agentruntime.Attempt {
		return agentruntime.Attempt{ID: id, Prompt: "fixture", Files: workflow.LiveDeveloperBaseFiles(), Writable: []string{"credit.go"}}
	}
	hold := offlinefixture.Script{Hold: conformance.Holding}
	if root := os.Getenv("GAO_PROBE_RESTART_JOURNAL"); root != "" {
		r := OfflineRuntime(env.manager(t, root), env.image, agent.Developer, hold)
		r.OnEvent = func(e agentruntime.Event) {
			if e.Kind == agentruntime.TextDelta {
				fmt.Println(e.Text)
			}
		}
		_, err := r.Run(t.Context(), attempt(os.Getenv("GAO_PROBE_RESTART_JOB")))
		t.Fatal("held attempt ended", err)
	}
	root, id := filepath.Join(t.TempDir(), "crash"), fmt.Sprintf("restart-%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	process := exec.CommandContext(ctx, os.Args[0], "-test.run", "^TestCodexAppServerRestart$")
	process.Env = append(os.Environ(), "GAO_PROBE_RESTART_JOURNAL="+root, "GAO_PROBE_RESTART_JOB="+id)
	process.Stderr = io.Discard
	out, err := process.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	held := false
	for scan := bufio.NewScanner(out); !held && scan.Scan(); {
		held = strings.Contains(scan.Text(), conformance.Holding)
	}
	_ = process.Process.Kill()
	_ = process.Wait()
	m := env.manager(t, root)
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		_, _ = m.Reconcile(cleanup, id)
	}()
	if !held {
		t.Fatal("no model request was in flight")
	}
	running, err := exec.CommandContext(ctx, env.docker, "inspect", "--format", "{{.State.Running}}", "gao-"+id).Output()
	if err != nil || strings.TrimSpace(string(running)) != "true" {
		t.Fatalf("expected an orphaned workload: %q %v", running, err)
	}
	recovered, err := m.RecoverPending(ctx)
	if err != nil || len(recovered) != 1 || recovered[0].JobID != id || !recovered[0].Stopped || recovered[0].Quarantined {
		t.Fatalf("restart stop proof: %+v %v", recovered, err)
	}
	env.removed(t, id)
	if _, err := OfflineRuntime(m, env.image, agent.Developer, hold).Run(ctx, attempt(id)); !errors.Is(err, sandbox.ErrAlreadySubmitted) {
		t.Fatalf("restart replayed the attempt: %v", err)
	}
}

func TestAppServerRefusesUnsafeConfiguration(t *testing.T) {
	good := AppServer{Binary: "/bin/false", Version: "1", Role: agent.Developer, Model: "m", Endpoint: "http://127.0.0.1:1/v1", Workspace: "/", Prompt: "p"}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*AppServer){
		"remote endpoint":   func(a *AppServer) { a.Endpoint = "http://203.0.113.1:80/v1" },
		"host name":         func(a *AppServer) { a.Endpoint = "http://localhost:80/v1" },
		"credential in URL": func(a *AppServer) { a.Endpoint = "http://user:pass@127.0.0.1:80/v1" },
		"relative binary":   func(a *AppServer) { a.Binary = "codex" },
		"empty prompt":      func(a *AppServer) { a.Prompt = "" },
	} {
		bad := good
		change(&bad)
		if err := bad.Run(t.Context(), agentruntime.NewReporter(io.Discard)); agentruntime.CodeOf(err) != agentruntime.UnsupportedRuntime {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	if err := good.Run(t.Context(), agentruntime.NewReporter(io.Discard)); agentruntime.CodeOf(err) != agentruntime.UnsupportedRuntime {
		t.Errorf("unpinned binary accepted: %v", err)
	}
}
