package acceptance

import (
	"context"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
)

type AttemptRunner interface {
	Run(context.Context, agentruntime.Attempt) (agentruntime.Outcome, error)
}

// RuntimeDeveloper lets an agent runtime propose edits for RunCandidate. The
// service still checks scope, approvals and the frozen tests itself.
type RuntimeDeveloper struct {
	Runner AttemptRunner
	// AttemptID is durable. Each repair adds its number, so a restarted
	// process cannot submit the same proposal twice.
	AttemptID string
	Prompt    string
	// Writable holds the change paths of the approved plan.
	Writable []string

	proposals int
}

func (d *RuntimeDeveloper) Propose(ctx context.Context, input CandidateInput, feedback string) (Development, error) {
	d.proposals++
	files := make(map[string][]byte, len(input.Paths()))
	for _, name := range input.Paths() {
		files[name], _ = input.File(name)
	}
	prompt := d.Prompt
	if feedback != "" {
		prompt += "\n\nResult of the previous attempt:\n" + feedback
	}
	outcome, err := d.Runner.Run(ctx, agentruntime.Attempt{ID: fmt.Sprintf("%s-p%d", d.AttemptID, d.proposals), Prompt: prompt, Files: files, Writable: d.Writable})
	result := Development{Stopped: outcome.Stop.Confirmed}
	if err != nil {
		return result, err
	}
	for _, change := range outcome.Changes {
		result.Edits = append(result.Edits, Edit{Path: change.Path, Contents: change.Contents, Delete: change.Deleted})
	}
	return result, nil
}
