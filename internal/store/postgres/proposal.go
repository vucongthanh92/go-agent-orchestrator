package postgres

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

func (s Tasks) Proposal(ctx context.Context, project, owner, id string) (workflow.Proposal, error) {
	run, err := s.RunStatus(ctx, project, owner, id)
	if err != nil {
		return workflow.Proposal{}, err
	}
	plan, tests := workflow.FixtureContract()
	if run.PlanDigest == nil || *run.PlanDigest != plan {
		return workflow.Proposal{}, errors.New("proposal unavailable")
	}
	includeTests := run.TestsDigest != nil && *run.TestsDigest == tests
	if run.TestsDigest != nil && !includeTests {
		return workflow.Proposal{}, errors.New("acceptance contract changed")
	}
	return workflow.FixtureProposal(includeTests), nil
}
