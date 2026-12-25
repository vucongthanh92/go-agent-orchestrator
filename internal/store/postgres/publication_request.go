package postgres

import (
	"context"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

func (s Tasks) RequestPublication(ctx context.Context, project, owner, id string, input task.Approval) (task.RunStatus, error) {
	if input.Kind != "publish" || input.Decision != "approved" {
		return task.RunStatus{}, task.ErrKeyConflict
	}
	var result task.RunStatus
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.authorizeMutation(tx, ctx, project, owner); err != nil {
			return err
		}
		var prior int64
		if err := tx.Table("runs").Joins("JOIN tasks ON tasks.id=runs.task_id").
			Where("runs.id=? AND runs.project_id=? AND tasks.owner_id=? AND runs.state IN('PUBLISHING','PR_CREATED') AND runs.cancel_requested_at IS NULL", id, project, owner).
			Where("runs.base_sha=? AND runs.candidate_sha=? AND runs.plan_digest=? AND runs.tests_digest=?", input.BaseSHA, input.CandidateSHA, input.PlanDigest, input.TestsDigest).
			Where("EXISTS(SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.actor_id=? AND a.kind='publish' AND a.decision='approved' AND a.policy_digest=?)", owner, input.PolicyDigest).
			Count(&prior).Error; err != nil {
			return err
		}
		if prior == 1 {
			var err error
			result, err = (Tasks{DB: tx}).RunStatus(ctx, project, owner, id)
			return err
		}
		var err error
		result, err = (Tasks{DB: tx, TeamAccess: s.TeamAccess}).Approve(ctx, project, owner, id, input)
		return err
	})
	return result, err
}
