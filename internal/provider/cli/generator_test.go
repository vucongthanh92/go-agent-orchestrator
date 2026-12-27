package cli_test

import (
	"context"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/claude"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/gemini"
	"strings"
	"testing"
	"time"
)

type fixtureExecutor struct {
	output  string
	stopped bool
	err     error
	command cli.Command
	calls   int
	wait    bool
}

func (f *fixtureExecutor) Preflight(_ context.Context, r cli.Requirement) error {
	if !r.TextOnly || !r.IsolatedCredentials || r.Version == "" {
		return errors.New("bad requirement")
	}
	return nil
}
func (f *fixtureExecutor) Execute(ctx context.Context, c cli.Command) (cli.Result, error) {
	f.command = c
	f.calls++
	if f.wait {
		<-ctx.Done()
		return cli.Result{Stopped: true}, ctx.Err()
	}
	return cli.Result{Stdout: []byte(f.output), Stopped: f.stopped}, f.err
}
func TestAdapters(t *testing.T) {
	cases := []struct {
		name, provider, output, session string
		new                             func(cli.Executor, string) cli.Generator
	}{
		{"claude", "anthropic", `{"type":"result","subtype":"success","result":"{\"ok\":true}","session_id":"fixture","usage":{"input_tokens":3}}`, "fixture", claude.New},
		{"codex", "openai", "{\"type\":\"thread.started\",\"thread_id\":\"fixture\"}\n{\"type\":\"turn.started\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"{\\\"ok\\\":true}\"}}\n{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":3}}", "fixture", codex.New},
		{"gemini", "google", `{"response":"{\"ok\":true}","stats":{"models":{}}}`, "", gemini.New},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			executor := &fixtureExecutor{output: tt.output, stopped: true}
			g := tt.new(executor, "fixture-only")
			result, err := g.Generate(context.Background(), agent.Profile{Model: agent.Model{ProviderID: tt.provider, ID: "fixture-model"}}, "synthetic request")
			if err != nil || result.Text != `{"ok":true}` || result.SessionID != tt.session || !result.Stopped || len(result.ReportedUsage) == 0 {
				t.Fatalf("normalization: %+v %v", result, err)
			}
			if executor.calls != 1 || executor.command.Stdin != "synthetic request" || executor.command.MaxOutput != 1<<20 {
				t.Fatal("missing execution limits")
			}
			for _, arg := range executor.command.Args {
				if strings.Contains(arg, "synthetic request") {
					t.Fatal("prompt leaked into argv")
				}
			}
		})
	}
}
func TestFailClosed(t *testing.T) {
	for _, tt := range []struct {
		name, output string
		stopped      bool
		err          error
	}{
		{"unknown-stop", `{"response":"ok"}`, false, nil},
		{"malformed", `not-json`, true, nil},
		{"empty-envelope", `   `, true, nil},
		{"empty-response", `{"response":""}`, true, nil},
		{"provider-error", `{"error":{"message":"secret response must not leak"}}`, true, nil},
		{"overflow", strings.Repeat("x", (1<<20)+1), true, nil},
		{"execution-error", `{"response":"ok"}`, true, errors.New("fixture failure")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fixtureExecutor{output: tt.output, stopped: tt.stopped, err: tt.err}
			g := gemini.New(f, "fixture-only")
			r, err := g.Generate(context.Background(), agent.Profile{Model: agent.Model{ProviderID: "google", ID: "fixture"}}, "fixture")
			if err == nil || r.Text != "" {
				t.Fatal("accepted failed result")
			}
			if !tt.stopped && !errors.Is(err, cli.ErrStopUnconfirmed) {
				t.Fatal("lost quarantine signal")
			}
			if strings.Contains(err.Error(), "secret response") {
				t.Fatal("raw provider content leaked")
			}
		})
	}
}
func TestCancellationAndUnconfigured(t *testing.T) {
	f := &fixtureExecutor{wait: true}
	g := gemini.New(f, "fixture-only")
	g.Timeout = time.Millisecond
	r, err := g.Generate(context.Background(), agent.Profile{Model: agent.Model{ProviderID: "google", ID: "fixture"}}, "fixture")
	if !errors.Is(err, context.DeadlineExceeded) || !r.Stopped || f.calls != 1 {
		t.Fatal("lost executor cancellation result")
	}
	if !errors.Is(gemini.New(nil, "").Preflight(context.Background()), cli.ErrUnavailable) {
		t.Fatal("unconfigured provider enabled")
	}
}
func TestRejectToolsAndBrokenStreams(t *testing.T) {
	for _, raw := range []string{
		`{"type":"turn.completed"}`,
		"{\"type\":\"thread.started\",\"thread_id\":\"x\"}\n{\"type\":\"turn.started\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"command_execution\"}}",
		"{\"type\":\"thread.started\",\"thread_id\":\"x\"}\n{\"type\":\"thread.started\",\"thread_id\":\"y\"}",
	} {
		if _, err := codex.Decode([]byte(raw)); err == nil {
			t.Fatal("accepted invalid Codex stream")
		}
	}
	if _, err := claude.Decode([]byte(`{"type":"result","subtype":"success","result":"ok","permission_denials":[{}]}`)); err == nil {
		t.Fatal("accepted tool request")
	}
}

func TestAlreadyCancelledDoesNotExecute(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fixtureExecutor{output: `{"response":"fixture"}`, stopped: true}
	g := gemini.New(f, "fixture-only")
	r, err := g.Generate(ctx, agent.Profile{Model: agent.Model{ProviderID: "google", ID: "fixture"}}, "fixture")
	if !errors.Is(err, context.Canceled) || !r.Stopped || f.calls != 0 {
		t.Fatal("submitted after cancellation")
	}
}

type uncertainPreflight struct{}

func (uncertainPreflight) Preflight(context.Context, cli.Requirement) error {
	return cli.ErrStopUnconfirmed
}
func (uncertainPreflight) Execute(context.Context, cli.Command) (cli.Result, error) {
	panic("must not submit after uncertain preflight")
}
func TestPreflightCannotLoseUnknownStop(t *testing.T) {
	g := claude.New(uncertainPreflight{}, "fixture-only")
	r, err := g.Generate(t.Context(), agent.Profile{Model: agent.Model{ProviderID: "anthropic", ID: "fixture"}}, "fixture")
	if r.Stopped || !errors.Is(err, cli.ErrStopUnconfirmed) {
		t.Fatal("preflight lost quarantine proof")
	}
}
