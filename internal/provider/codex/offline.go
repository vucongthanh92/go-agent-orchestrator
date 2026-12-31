//go:build darwin || linux

package codex

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/modelchannel"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
)

// OfflineText exercises the pinned Codex JSONL text contract without starting
// a native CLI or accepting any workspace, tool runner or credential source.
type OfflineText struct{ Channel *modelchannel.Channel }

func (t OfflineText) GenerateRole(ctx context.Context, role agent.Role, profile agent.Profile, prompt string, observer func(string) error) (agent.Generation, error) {
	if t.Channel == nil {
		return agent.Generation{Stopped: true}, modelchannel.ErrBinding
	}
	b := t.Channel.Binding()
	if b.Role == agent.Developer || role != b.Role || profile.ID != b.ProfileID || profile.Model != b.Model {
		return agent.Generation{Stopped: true}, modelchannel.ErrBinding
	}
	result, err := New(textFixture{t.Channel}, "fixture-only").Generate(ctx, profile, prompt)
	if err == nil && observer != nil {
		err = observer(result.SessionID)
	}
	if err != nil {
		t.Channel.Pause()
		result.Text = ""
	}
	return result, err
}

type textFixture struct{ channel *modelchannel.Channel }

func (t textFixture) Preflight(ctx context.Context, req cli.Requirement) error {
	if req.Runtime != "codex" || req.Version != "fixture-only" || !req.TextOnly || !req.IsolatedCredentials {
		return cli.ErrUnavailable
	}
	return ctx.Err()
}

func (t textFixture) Execute(ctx context.Context, cmd cli.Command) (cli.Result, error) {
	b := t.channel.Binding()
	if err := t.Preflight(ctx, cmd.Requirement); err != nil {
		return cli.Result{Stopped: true}, err
	}
	if len(cmd.Settings) != 0 || !slices.Equal(cmd.Args, New(nil, "fixture-only").Contract.Args(b.Model)) {
		return cli.Result{Stopped: true}, modelchannel.ErrBinding
	}
	reply, err := t.channel.Exchange(ctx, b, cmd.Stdin)
	return cli.Result{Stdout: reply.Body, Stopped: !errors.Is(err, agent.ErrStopUnconfirmed)}, err
}

// OfflineDeveloper is a proof of the protected Developer boundary for the
// duplicate-credit fixture. The broker supplies candidate bytes as data.
// The isolated job can only materialize those bytes using the fixed command.
type OfflineDeveloper struct {
	Channel  *modelchannel.Channel
	Executor runner.SandboxExecutor
	Files    map[string][]byte
}

func (d OfflineDeveloper) Preflight(ctx context.Context) error {
	if d.Channel == nil || d.Channel.Binding().Role != agent.Developer {
		return modelchannel.ErrBinding
	}
	return d.materializer().Preflight(ctx)
}

func (d OfflineDeveloper) materializer() runner.AssignedDeveloper {
	return runner.AssignedDeveloper{Executor: d.Executor, Files: d.Files, Argv: []string{"/bin/cp", "/workspace/task-prompt.txt", "/workspace/credit.go"}}
}

func (d OfflineDeveloper) Develop(ctx context.Context, selected agent.AssignedAgent, prompt string) (agent.Generation, error) {
	stopped := agent.Generation{Stopped: true}
	if err := d.Preflight(ctx); err != nil {
		return stopped, err
	}
	b := d.Channel.Binding()
	if selected.Runtime != "codex" || selected.Model != b.Model || selected.ProfileID != b.ProfileID {
		return stopped, modelchannel.ErrBinding
	}
	reply, err := d.Channel.Exchange(ctx, b, prompt)
	if err != nil {
		return agent.Generation{Stopped: !errors.Is(err, agent.ErrStopUnconfirmed)}, err
	}
	var proposal map[string]string
	if cli.Object(reply.Body, &proposal) != nil || len(proposal) != 1 ||
		strings.TrimSpace(proposal["source"]) == "" || len(proposal["source"]) > 16<<10 || strings.ContainsRune(proposal["source"], 0) {
		d.Channel.Pause()
		return stopped, modelchannel.ErrResponse
	}
	materializer := d.materializer()
	materializer.JobID = "codex-dev-" + reply.OperationID
	result, err := materializer.Develop(ctx, selected, proposal["source"])
	if err != nil {
		d.Channel.Pause()
	}
	return result, err
}
