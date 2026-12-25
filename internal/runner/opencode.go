//go:build darwin || linux

package runner

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/opencode"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

// OpenCodeStep executes one caller-provisioned prompt in an isolated workspace.
// The caller owns the approved scope, workspace, model and environment.
type OpenCodeStep struct {
	Binary    string
	Workspace string
	Model     string
	Prompt    string
	Env       []string
	OnEvent   func(opencode.Event)
}

// Execute leaves successful output for independent verification. An interrupted
// process yields worker stop evidence only when its process group is gone.
func (s OpenCodeStep) Execute(ctx context.Context, _ worker.Claim) (string, error) {
	result, err := opencode.Run(ctx, s.Binary, s.Workspace, s.Model, s.Prompt, s.Env, s.OnEvent)
	if err != nil {
		if errors.Is(err, opencode.ErrStopUnconfirmed) {
			return "", errors.Join(worker.ErrTerminationUnconfirmed, err)
		}
		if ctx.Err() != nil && result.Stopped && !errors.Is(err, opencode.ErrStopUnconfirmed) {
			return "", worker.ErrStoppedAfterCancel
		}
		return "", err
	}
	return "NEEDS_HUMAN", nil
}
