//go:build darwin || linux

package runner

import (
	"context"
	"errors"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

type sandboxFixture struct {
	result sandbox.Result
	err    error
	job    sandbox.Job
}

func (f *sandboxFixture) Run(_ context.Context, job sandbox.Job) (sandbox.Result, error) {
	f.job = job
	return f.result, f.err
}

func TestSandboxBridgeCannotSelfApprove(t *testing.T) {
	for _, tc := range []struct {
		name              string
		stopped           bool
		inputErr, wantErr error
		next              string
	}{
		{"success still needs verification", true, nil, nil, "NEEDS_HUMAN"},
		{"stopped cancellation", true, context.Canceled, worker.ErrStoppedAfterCancel, ""},
		{"unknown termination", false, sandbox.ErrStopUnconfirmed, worker.ErrTerminationUnconfirmed, ""},
		{"duplicate needs reconciliation", false, sandbox.ErrAlreadySubmitted, worker.ErrTerminationUnconfirmed, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &sandboxFixture{result: sandbox.Result{Stopped: tc.stopped}, err: tc.inputErr}
			next, err := (SandboxStep{Executor: f, Argv: []string{"/bin/true"}}).Execute(t.Context(), worker.Claim{ID: "run", Fence: 7})
			if next != tc.next || !errors.Is(err, tc.wantErr) || f.job.ID != "run-f7" {
				t.Fatalf("wrong bridge result %s %v", next, err)
			}
		})
	}
}
