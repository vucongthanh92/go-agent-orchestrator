package postgres

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s Tasks) Approve(ctx context.Context, project, owner, id string, input task.Approval) (task.RunStatus, error) {
	var result task.RunStatus
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.authorizeMutation(tx, ctx, project, owner); err != nil {
			return err
		}
		var projectRow struct{ ID string }
		if err := tx.Table("projects").Select("id").Where("id=?", project).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&projectRow).Error; err != nil {
			return err
		}
		var run struct {
			ID           string
			TaskID       string
			State        string
			StateVersion int64
			BaseSHA      string
			PlanDigest   string
			TestsDigest  string
			PolicyDigest string
			CandidateSHA string
			Cancelled    bool
		}
		err := tx.Table("runs").Select("runs.id,runs.task_id,runs.state,runs.state_version,runs.base_sha,runs.plan_digest,runs.tests_digest,runs.candidate_sha,policy_versions.digest AS policy_digest,runs.cancel_requested_at IS NOT NULL AS cancelled").
			Joins("JOIN tasks ON tasks.id=runs.task_id").
			Joins("JOIN policy_versions ON policy_versions.id=runs.policy_version_id").
			Where("runs.id=? AND runs.project_id=? AND tasks.owner_id=?", id, project, owner).
			Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "runs"}}).Take(&run).Error
		if err != nil {
			return err
		}
		if input.Decision != "approved" && input.Decision != "rejected" {
			return task.ErrKeyConflict
		}
		if run.Cancelled || run.StateVersion != input.ExpectedVersion || run.BaseSHA != input.BaseSHA ||
			run.PlanDigest != input.PlanDigest || run.PolicyDigest != input.PolicyDigest {
			return task.ErrKeyConflict
		}
		next := ""
		switch {
		case input.Kind == "plan" && run.State == "WAITING_PLAN_APPROVAL":
			next = "TEST_DESIGN"
		case input.Kind == "tests" && run.State == "WAITING_TEST_APPROVAL" && run.TestsDigest != "" && run.TestsDigest == input.TestsDigest:
			next = "RETRYING"
		case input.Kind == "publish" && run.State == "READY_FOR_PR" && run.CandidateSHA != "" && run.CandidateSHA == input.CandidateSHA && run.TestsDigest == input.TestsDigest:
			next = "PUBLISHING"
		default:
			return task.ErrKeyConflict
		}
		if input.Decision == "rejected" {
			next = "NEEDS_HUMAN"
		}
		if run.PlanDigest == "" || input.PolicyDigest == "" {
			return errors.New("approval digests unavailable")
		}
		err = tx.Exec(`INSERT INTO approvals(id,run_id,actor_id,kind,decision,base_sha,plan_digest,tests_digest,policy_digest,candidate_sha)
		    VALUES(gen_random_uuid(),?::text::uuid,?::text::uuid,?,?,?,?,NULLIF(?,''),?,NULLIF(?,''))`,
			id, owner, input.Kind, input.Decision, input.BaseSHA, input.PlanDigest, input.TestsDigest, input.PolicyDigest, input.CandidateSHA).Error
		if err != nil {
			return err
		}
		result = task.RunStatus{ID: id, TaskID: run.TaskID, State: next, StateVersion: run.StateVersion + 1}
		if err := tx.Table("runs").Where("id=?", id).Updates(map[string]any{"state": next, "state_version": result.StateVersion, "updated_at": gorm.Expr("clock_timestamp()")}).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
		    VALUES(gen_random_uuid(),?::text::uuid,'user',?,'APPROVAL_RECORDED',?)`, id, owner, result.StateVersion).Error
	})
	return result, err
}
