// Package cli defines the trusted execution boundary for native model CLIs.
// Native launch is available only for supported text-only contracts; read-only
// flags alone do not establish that boundary, so native Codex remains blocked.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

var ErrUnavailable = errors.New("CLI runtime unavailable before submission")
var ErrStopUnconfirmed = agent.ErrStopUnconfirmed

type Requirement struct {
	Runtime             string
	Version             string
	TextOnly            bool
	IsolatedCredentials bool
}

// Command is immutable request data. Prompt is stdin, never a shell argument.
// Settings are private files relative to a disposable executor-owned directory.
type Command struct {
	Requirement Requirement
	Args        []string
	Stdin       string
	Settings    map[string]string
	MaxOutput   int
}
type Result struct {
	Stdout  []byte
	Stopped bool
}

// Executor is trusted control-plane code, never model-provided code. Preflight
// cannot submit to a model. Execute must enforce the requirement, scrub ambient
// config/env, limit output, honor context, confirm full teardown and quarantine
// on uncertainty. Its errors must not contain prompts, credentials or raw output.
type Executor interface {
	Preflight(context.Context, Requirement) error
	Execute(context.Context, Command) (Result, error)
}
type Response struct {
	Text      string
	SessionID string
	Usage     json.RawMessage
}
type Contract struct {
	Runtime, ModelProvider string
	Args                   func(agent.Model) []string
	Settings               map[string]string
	Decode                 func([]byte) (Response, error)
}
type Generator struct {
	Contract Contract
	Version  string
	Executor Executor
	Timeout  time.Duration
}

func (g Generator) Preflight(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if g.Executor == nil || strings.TrimSpace(g.Version) == "" {
		return ErrUnavailable
	}
	if g.Timeout <= 0 || g.Timeout > 2*time.Minute || g.Contract.Runtime == "" || g.Contract.Decode == nil || g.Contract.Args == nil {
		return errors.New("invalid CLI configuration")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return g.Executor.Preflight(ctx, g.requirement())
}
func (g Generator) requirement() Requirement {
	return Requirement{Runtime: g.Contract.Runtime, Version: g.Version, TextOnly: true, IsolatedCredentials: true}
}
func (g Generator) Generate(ctx context.Context, profile agent.Profile, prompt string) (agent.Generation, error) {
	result := agent.Generation{Stopped: true}
	if len(prompt) > 64<<10 || strings.TrimSpace(prompt) == "" || strings.ContainsRune(prompt, 0) || profile.Model.ProviderID != g.Contract.ModelProvider || !Identifier(profile.Model.ID) || profile.Model.Variant != "" {
		return result, errors.New("invalid CLI model or prompt")
	}
	ctx, cancel := context.WithTimeout(ctx, g.Timeout)
	defer cancel()
	if err := g.Preflight(ctx); err != nil {
		result.Stopped = !errors.Is(err, ErrStopUnconfirmed)
		return result, err
	}
	settings := make(map[string]string, len(g.Contract.Settings))
	for k, v := range g.Contract.Settings {
		settings[k] = v
	}
	executed, err := g.Executor.Execute(ctx, Command{Requirement: g.requirement(), Args: g.Contract.Args(profile.Model), Stdin: prompt, Settings: settings, MaxOutput: 1 << 20})
	result.Stopped = executed.Stopped
	if !executed.Stopped {
		return result, errors.Join(ErrStopUnconfirmed, err)
	}
	if ctx.Err() != nil || err != nil {
		return result, errors.Join(ctx.Err(), err)
	}
	if len(executed.Stdout) > 1<<20 {
		return result, errors.New("CLI output limit exceeded")
	}
	response, err := g.Contract.Decode(executed.Stdout)
	if err != nil {
		return result, err
	}
	if len(response.Usage) > 4096 {
		return result, errors.New("CLI usage limit exceeded")
	}
	if strings.TrimSpace(response.Text) == "" || len(response.Text) > 32<<10 || (response.SessionID != "" && !Identifier(response.SessionID)) {
		return result, errors.New("invalid CLI text response")
	}
	result.Text, result.SessionID = response.Text, response.SessionID
	result.ReportedUsage = append(json.RawMessage(nil), response.Usage...)
	return result, nil
}
func Identifier(s string) bool {
	return s != "" && len(s) < 200 && !strings.HasPrefix(s, "-") && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:-/", r))
	}) < 0
}

// Object accepts one JSON object, never arrays, trailing objects or malformed data.
func Object(raw []byte, target any) error {
	if len(bytes.TrimSpace(raw)) == 0 || len(raw) > 1<<20 || bytes.TrimSpace(raw)[0] != '{' || json.Unmarshal(raw, target) != nil {
		return errors.New("invalid CLI JSON envelope")
	}
	return nil
}
