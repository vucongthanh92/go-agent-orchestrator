//go:build darwin || linux

package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

type SandboxExecutor interface {
	Run(context.Context, sandbox.Job) (sandbox.Result, error)
}

// SandboxStep is a lifecycle bridge, not a verification or approval gate.
// Successful execution still requires independent checks in the workflow.
type SandboxStep struct {
	Executor SandboxExecutor
	Files    map[string][]byte
	Argv     []string
	OnResult func(sandbox.Result)
}

func (s SandboxStep) Execute(ctx context.Context, claim worker.Claim) (string, error) {
	if s.Executor == nil {
		return "NEEDS_HUMAN", errors.New("sandbox executor required")
	}
	result, err := s.Executor.Run(ctx, sandbox.Job{ID: fmt.Sprintf("%s-f%d", claim.ID, claim.Fence), Files: s.Files, Argv: s.Argv})
	if !result.Stopped || errors.Is(err, sandbox.ErrStopUnconfirmed) {
		return "", errors.Join(worker.ErrTerminationUnconfirmed, err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "", worker.ErrStoppedAfterCancel
	}
	if err == nil && s.OnResult != nil {
		s.OnResult(result)
	}
	return "NEEDS_HUMAN", nil
}
