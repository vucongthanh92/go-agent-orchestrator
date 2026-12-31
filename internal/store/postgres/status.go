package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The run's own policy version decides, so a later profile never applies to it.
const runStatusColumns = `runs.id, runs.task_id, runs.state, runs.state_version, runs.cancel_requested_at,
	runs.base_sha, runs.candidate_sha, runs.plan_digest, runs.tests_digest, runs.recovery_stop_confirmed_at,
	policy_versions.digest AS policy_digest, runs.stop_reason,
	CASE WHEN EXISTS (SELECT 1 FROM task_intake i WHERE i.task_id=runs.task_id AND COALESCE(i.request_payload->>'fixture_id','')<>'') THEN 'fixture'
	WHEN policy_versions.config_json->'execution_profile' IS NOT NULL THEN 'repository' ELSE 'handoff' END AS execution`

func scopedRuns(db *gorm.DB, project, owner string) *gorm.DB {
	query := db.Table("runs").Joins("JOIN tasks ON tasks.id = runs.task_id").
		Joins("JOIN policy_versions ON policy_versions.id=runs.policy_version_id").
		Where("runs.project_id = ?", project)
	if owner != "" {
		query = query.Where("tasks.owner_id = ?", owner)
	}
	return query
}

func (s Tasks) RunStatus(ctx context.Context, project, owner, id string) (task.RunStatus, error) {
	if s.ProjectReads {
		owner = ""
	}
	var result task.RunStatus
	err := scopedRuns(s.DB.WithContext(ctx), project, owner).
		Select(runStatusColumns).
		Where("runs.id = ?", id).Take(&result).Error
	return result, err
}

func (s Tasks) TaskStatus(ctx context.Context, project, owner, id string) (task.Status, error) {
	if s.ProjectReads {
		owner = ""
	}
	result := task.Status{Runs: []task.RunStatus{}}
	var found struct{ ID string }
	query := s.DB.WithContext(ctx).Table("tasks").Select("id").Where("id = ? AND project_id = ?", id, project)
	if owner != "" {
		query = query.Where("owner_id = ?", owner)
	}
	if err := query.Take(&found).Error; err != nil {
		return result, err
	}
	result.ID = found.ID
	err := scopedRuns(s.DB.WithContext(ctx), project, owner).
		Select(runStatusColumns).
		Where("runs.task_id = ?", id).Order("runs.queued_at, runs.id").Scan(&result.Runs).Error
	return result, err
}

func (s Tasks) CancelRun(ctx context.Context, project, owner, id string) (task.RunStatus, error) {
	var result task.RunStatus
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.authorizeMutation(tx, ctx, project, owner); err != nil {
			return err
		}
		err := scopedRuns(tx, project, owner).
			Select("runs.id, runs.task_id, runs.state, runs.state_version, runs.cancel_requested_at").
			Where("runs.id = ?", id).
			Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "runs"}}).Take(&result).Error
		if err != nil {
			return err
		}
		if result.CancelRequestedAt != nil {
			return nil
		}
		switch result.State {
		case "MERGED", "CANCELLED", "FAILED", "NEEDS_HUMAN", "PUBLISHING":
			return task.ErrKeyConflict
		}
		var at time.Time
		if err := tx.Raw("SELECT clock_timestamp()").Row().Scan(&at); err != nil {
			return err
		}
		result.CancelRequestedAt = &at
		result.StateVersion++
		updates := map[string]any{
			"cancel_requested_at": at, "state_version": result.StateVersion, "updated_at": at,
		}
		var idle bool
		if err := tx.Raw("SELECT worker_id IS NULL FROM runs WHERE id=?::text::uuid", id).Row().Scan(&idle); err != nil {
			return err
		}
		if idle {
			updates["state"] = "CANCELLED"
			updates["cancelled_at"] = at
			result.State = "CANCELLED"
		}
		if err := tx.Table("runs").Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO audit_events
		    (id, run_id, actor_type, actor_id, event_type, state_version)
		    VALUES (gen_random_uuid(), ?::text::uuid, 'user', ?, 'CANCEL_REQUESTED', ?)`,
			id, owner, result.StateVersion).Error; err != nil {
			return err
		}
		if idle {
			return tx.Exec(`INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
		    VALUES(gen_random_uuid(),?::text::uuid,'system','idle-cancellation','RUN_CANCELLED',?)`, id, result.StateVersion).Error
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return result, err
}

func IsNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
