package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

func (s Tasks) Proposal(ctx context.Context, project, owner, id string) (workflow.Proposal, error) {
	run, err := s.RunStatus(ctx, project, owner, id)
	if err != nil {
		return workflow.Proposal{}, err
	}
	var saved struct{ Bundle []byte }
	if err := s.DB.WithContext(ctx).Table("live_workflows").Where("run_id=?", id).Take(&saved).Error; err == nil {
		var b workflow.LiveBundle
		if json.Unmarshal(saved.Bundle, &b) != nil || run.PlanDigest == nil || b.PlanDigest != *run.PlanDigest || (run.TestsDigest != nil && b.TestsDigest != *run.TestsDigest) {
			return workflow.Proposal{}, errors.New("live proposal changed")
		}
		return workflow.LiveProposal(b), nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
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
