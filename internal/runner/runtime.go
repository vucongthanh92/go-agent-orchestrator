//go:build darwin || linux

package runner

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

// RuntimeRunner runs one agent attempt in the existing sandbox. It adds event
// and scope checks. Launch, isolation, stop proof and the journal stay with the
// sandbox manager.
type RuntimeRunner struct {
	Executor SandboxExecutor
	Profile  agentruntime.Profile
	// Command builds the trusted container command for an attempt.
	Command func(agentruntime.Attempt) ([]string, error)
	// OnEvent is optional, must return promptly and must treat data as untrusted.
	OnEvent func(agentruntime.Event)
	Now     func() time.Time
}

func (r RuntimeRunner) Run(ctx context.Context, attempt agentruntime.Attempt) (agentruntime.Outcome, error) {
	outcome := agentruntime.Outcome{Fingerprint: r.Profile.Fingerprint(), Stop: agentruntime.Stop{Confirmed: true, Reason: "NOT_STARTED"}}
	if r.Executor == nil || r.Command == nil {
		return outcome, agentruntime.Fail(agentruntime.UnsupportedRuntime, "runtime is not configured")
	}
	if err := r.Profile.Check(); err != nil {
		return outcome, err
	}
	developer := r.Profile.Role == agent.Developer
	if developer != (len(attempt.Files) > 0) || developer != (len(attempt.Writable) > 0) {
		return outcome, agentruntime.Fail(agentruntime.CandidateRejected, "only a Developer receives files and a writable scope")
	}
	for _, name := range attempt.Writable {
		if !sandbox.SafePath(name) {
			return outcome, agentruntime.Fail(agentruntime.CandidateRejected, "unsafe writable path")
		}
	}
	argv, err := r.Command(attempt)
	if err != nil {
		return outcome, err
	}
	// The manager keeps its own copy of the input in the container. This copy
	// protects the comparison below from later changes by the caller.
	input := make(map[string][]byte, len(attempt.Files))
	for name, data := range attempt.Files {
		input[name] = bytes.Clone(data)
	}

	runCtx, abort := context.WithCancel(ctx)
	defer abort()
	collector := agentruntime.NewCollector(attempt.ID, r.Profile.Role, r.Now, r.OnEvent)
	result, runErr := r.Executor.Run(runCtx, sandbox.Job{ID: attempt.ID, Files: input, Argv: argv, OnOutput: func(data []byte) {
		if !collector.Consume(data) {
			abort() // stop a misbehaving workload instead of waiting for it
		}
	}})

	stop := agentruntime.Stop{Confirmed: result.Stopped && !result.Quarantined && !errors.Is(runErr, sandbox.ErrStopUnconfirmed),
		Quarantined: result.Quarantined, Reason: result.Reason, ContainerID: result.ContainerID}
	outcome = collector.Outcome(stop)
	outcome.Fingerprint = r.Profile.Fingerprint()
	if !stop.Confirmed {
		return outcome, errors.Join(agentruntime.Fail(agentruntime.StopUnconfirmed, "sandbox stop is not confirmed"), sandbox.ErrStopUnconfirmed, runErr)
	}
	if err := classify(ctx, collector, runErr); err != nil {
		return outcome, err
	}
	if developer {
		outcome.Changes, err = scopedChanges(input, result.Files, attempt.Writable)
		if err != nil {
			return outcome, err
		}
	} else if len(result.Files) != 0 {
		return outcome, agentruntime.Fail(agentruntime.CandidateRejected, "text role wrote files")
	}
	outcome.Text = collector.Text()
	return outcome, nil
}

// classify reports the most specific cause of a failed run. The original error
// stays joined so callers can still match context and sandbox errors.
func classify(ctx context.Context, collector *agentruntime.Collector, runErr error) error {
	if runErr == nil {
		return collector.Finish()
	}
	cause := collector.Err()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		cause = agentruntime.Fail(agentruntime.Timeout, "attempt deadline passed")
	case ctx.Err() != nil:
		cause = agentruntime.Fail(agentruntime.Cancelled, "attempt was cancelled")
	case cause != nil:
		// Our own abort produced the sandbox error. Report the violation only.
		return cause
	case errors.Is(runErr, context.DeadlineExceeded):
		cause = agentruntime.Fail(agentruntime.Timeout, "sandbox time limit passed")
	case errors.Is(runErr, sandbox.ErrOutputLimit):
		cause = agentruntime.Fail(agentruntime.OutputLimit, "sandbox output limit passed")
	default:
		// The adapter exits non-zero after it has reported a classified error.
		cause = collector.Finish()
		if cause == nil || agentruntime.CodeOf(cause) == agentruntime.ProtocolError {
			cause = agentruntime.Fail(agentruntime.ExecutionFailed, "runtime command failed")
		}
	}
	return errors.Join(cause, runErr)
}

func scopedChanges(input, output map[string][]byte, writable []string) ([]agentruntime.Change, error) {
	var changes []agentruntime.Change
	for name, data := range output {
		if before, ok := input[name]; ok && bytes.Equal(before, data) {
			continue
		}
		changes = append(changes, agentruntime.Change{Path: name, Contents: bytes.Clone(data)})
	}
	for name := range input {
		if _, ok := output[name]; !ok {
			changes = append(changes, agentruntime.Change{Path: name, Deleted: true})
		}
	}
	for _, change := range changes {
		if !slices.Contains(writable, change.Path) {
			return nil, agentruntime.Fail(agentruntime.CandidateRejected, "change outside the approved paths")
		}
	}
	slices.SortFunc(changes, func(a, b agentruntime.Change) int {
		if a.Path < b.Path {
			return -1
		}
		return 1
	})
	return changes, nil
}
