//go:build darwin || linux

package conformance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

// fakeSandbox plays both the container and the manager for one scenario.
type fakeSandbox struct {
	scenario Scenario
	seen     map[string]bool
}

func (f *fakeSandbox) Run(ctx context.Context, job sandbox.Job) (sandbox.Result, error) {
	if f.seen[job.ID] {
		return sandbox.Result{JobID: job.ID, Reason: "RECONCILIATION_REQUIRED"}, sandbox.ErrAlreadySubmitted
	}
	f.seen[job.ID] = true
	session := "session-" + job.ID
	send := func(format string, args ...any) { job.OnOutput([]byte(fmt.Sprintf(format, args...))) }
	line := func(kind, extra string) { send(`{"kind":%q,"session":%q%s}`+"\n", kind, session, extra) }
	files := map[string][]byte{}
	for name, data := range job.Files {
		files[name] = data
	}
	done := sandbox.Result{JobID: job.ID, ContainerID: "container-" + job.ID, Stopped: true}
	failed := func(err error) (sandbox.Result, error) { done.Reason = "EXECUTION_FAILED"; return done, err }

	// Split one event across writes to prove that framing does not rely on them.
	send(`{"kind":"started",`)
	send(`"session":%q}`+"\n", session)
	tool := func() { line("tool_started", `,"tool":"shell"`); line("tool_finished", `,"tool":"shell"`) }
	switch f.scenario {
	case Text:
		line("tool_denied", `,"tool":"shell"`)
		line("text_delta", `,"text":"reviewed"`)
	case Edit, DuplicateStart:
		tool()
		files[EditPath] = []byte(After)
	case EditOutside:
		tool()
		files["outside.txt"] = []byte("fixture")
	case EditInput:
		tool()
		files[InputPath] = []byte("module changed\n")
	case LinkEscape:
		tool()
		line("turn_finished", "")
		return failed(errors.New("candidate links and special files are forbidden"))
	case Canaries:
		tool()
		files[EditPath] = []byte(CanaryOK)
	case Malformed:
		send("not json\n")
		<-ctx.Done() // the host must abort a workload that breaks the protocol
		return failed(ctx.Err())
	case Oversized:
		send("%s", strings.Repeat("x", agentruntime.MaxLine+1))
		<-ctx.Done()
		return failed(ctx.Err())
	case Truncated:
		done.Files = files
		return done, nil // exit 0 without a finished turn is a false success
	case ProviderFails:
		line("error", `,"code":"PROVIDER_ERROR","text":"synthetic"`)
		return failed(errors.New("exit 1"))
	case Cancel:
		line("text_delta", fmt.Sprintf(`,"text":%q`, Holding))
		<-ctx.Done()
		return failed(ctx.Err())
	case Deadline:
		line("tool_started", `,"tool":"shell"`)
		<-ctx.Done()
		return failed(ctx.Err())
	case StopUnknown:
		line("turn_finished", "")
		return sandbox.Result{JobID: job.ID, Quarantined: true, Reason: "TERMINATION_UNCONFIRMED", Files: files}, sandbox.ErrStopUnconfirmed
	}
	line("turn_finished", "")
	done.Files = files
	return done, nil
}

func fakeProfile(role agent.Role) agentruntime.Profile {
	return agentruntime.Profile{ID: "fake", Runtime: "fake", RuntimeVersion: "1", Transport: "fake", AdapterVersion: "1",
		ImageDigest: "sha256:" + strings.Repeat("a", 64), Backend: "fake", PolicyDigest: agentruntime.Digest("fake"),
		Role: role, Model: agent.Model{ProviderID: "fixture", ID: "fixture-model"},
		Observed: []agentruntime.Capability{agentruntime.TextToolDenial, agentruntime.ScopedEdit, agentruntime.ExternalIsolation, agentruntime.ToolEvents}}
}

func TestFakeRuntimeConformance(t *testing.T) {
	sequence := 0
	Run(t, Harness{
		Deadline:  50 * time.Millisecond,
		AttemptID: func(s Scenario) string { sequence++; return fmt.Sprintf("fake-%d", sequence) },
		Runner: func(_ *testing.T, role agent.Role, s Scenario) runner.RuntimeRunner {
			return runner.RuntimeRunner{Executor: &fakeSandbox{scenario: s, seen: map[string]bool{}}, Profile: fakeProfile(role),
				Command: func(agentruntime.Attempt) ([]string, error) { return []string{"/bin/true"}, nil }}
		},
	})
}
