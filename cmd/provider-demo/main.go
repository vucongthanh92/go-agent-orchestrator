// provider-demo exercises native provider routing without executing a CLI,
// loading credentials or contacting a model. It is intentionally offline only.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/claude"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/gemini"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/routing"
)

type fixtureExecutor struct{}

func (fixtureExecutor) Preflight(context.Context, cli.Requirement) error { return nil }
func (fixtureExecutor) Execute(_ context.Context, c cli.Command) (cli.Result, error) {
	var output string
	switch c.Requirement.Runtime {
	case "claude":
		output = `{"type":"result","subtype":"success","session_id":"fixture-only","result":"{\"demo\":\"ok\"}"}`
	case "gemini":
		output = `{"response":"{\"demo\":\"ok\"}"}`
	case "codex":
		output = "{\"type\":\"thread.started\",\"thread_id\":\"fixture-only\"}\n{\"type\":\"turn.started\"}\n{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"{\\\"demo\\\":\\\"ok\\\"}\"}}\n{\"type\":\"turn.completed\"}"
	default:
		return cli.Result{Stopped: true}, errors.New("unknown fixture provider")
	}
	return cli.Result{Stdout: []byte(output), Stopped: true}, nil
}
func run(runtime string) error {
	executor := fixtureExecutor{}
	var g cli.Generator
	var modelProvider string
	switch runtime {
	case "claude":
		g = claude.New(executor, "fixture-only")
		modelProvider = "anthropic"
	case "codex":
		g = codex.New(executor, "fixture-only")
		modelProvider = "openai"
	case "gemini":
		g = gemini.New(executor, "fixture-only")
		modelProvider = "google"
	default:
		return errors.New("choose claude, codex or gemini")
	}
	p := routing.Profile{ID: "fixture-primary", Name: "Fixture Primary", Mode: "primary", Priority: 100, Roles: []string{"planner"}, Permissions: []string{"generate_text"}, Providers: []routing.Binding{{Runtime: "opencode", Model: agent.Model{ProviderID: "openai", ID: "fixture"}}, {Runtime: runtime, Model: agent.Model{ProviderID: modelProvider, ID: "fixture"}}}}
	router, err := routing.New([]routing.Profile{p}, map[string]routing.Backend{"opencode": {Version: "fixture-only", Generator: g, Ready: func(context.Context) error { return cli.ErrUnavailable }}, runtime: {Version: "fixture-only", Generator: g, Ready: g.Preflight}})
	if err != nil {
		return err
	}
	selected, err := router.Select(context.Background(), p.ID, "planner", "")
	if err != nil {
		return err
	}
	info := selected.Info()
	result, err := selected.Generate(context.Background(), info.Profile, "synthetic fixture; no runtime launched")
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Offline   bool         `json:"offline"`
		Selection routing.Info `json:"selection"`
		Text      string       `json:"text"`
		Stopped   bool         `json:"stopped"`
	}{true, info, result.Text, result.Stopped})
}
func validateTaskPlan(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return errors.New("task plan too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var plan agent.TaskPlan
	if err := decoder.Decode(&plan); err != nil {
		return errors.New("invalid task role configuration")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("trailing task role configuration")
	}
	snapshot, err := agent.FreezeTaskPlan(plan)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Offline    bool           `json:"offline"`
		Validation string         `json:"validation"`
		Digest     string         `json:"assignment_digest"`
		Task       agent.TaskPlan `json:"task"`
	}{true, "structure only; policy, approvals and runtime readiness not checked", snapshot.Digest(), snapshot.Plan()})
}
func main() {
	runtime := flag.String("provider", "codex", "offline fixture adapter: claude, codex, gemini")
	taskPlan := flag.String("task-plan", "", "validate a task assignment file offline; never execute stages")
	flag.Parse()
	var err error
	if *taskPlan != "" {
		err = validateTaskPlan(*taskPlan)
	} else {
		err = run(*runtime)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
