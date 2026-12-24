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

func scopedRuns(db *gorm.DB, project, owner string) *gorm.DB {
	return db.Table("runs").Joins("JOIN tasks ON tasks.id = runs.task_id").
		Where("runs.project_id = ? AND tasks.owner_id = ?", project, owner)
}

func (s Tasks) RunStatus(ctx context.Context, project, owner, id string) (task.RunStatus, error) {
	var result task.RunStatus
	err := scopedRuns(s.DB.WithContext(ctx), project, owner).
		Select("runs.id, runs.task_id, runs.state, runs.state_version, runs.cancel_requested_at").
		Where("runs.id = ?", id).Take(&result).Error
	return result, err
}

func (s Tasks) TaskStatus(ctx context.Context, project, owner, id string) (task.Status, error) {
	result := task.Status{Runs: []task.RunStatus{}}
	var found struct{ ID string }
	if err := s.DB.WithContext(ctx).Table("tasks").Select("id").
		Where("id = ? AND project_id = ? AND owner_id = ?", id, project, owner).Take(&found).Error; err != nil {
		return result, err
	}
	result.ID = found.ID
	err := scopedRuns(s.DB.WithContext(ctx), project, owner).
		Select("runs.id, runs.task_id, runs.state, runs.state_version, runs.cancel_requested_at").
		Where("runs.task_id = ?", id).Order("runs.queued_at, runs.id").Scan(&result.Runs).Error
	return result, err
}

func (s Tasks) CancelRun(ctx context.Context, project, owner, id string) (task.RunStatus, error) {
	var result task.RunStatus
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
		case "MERGED", "CANCELLED", "FAILED", "NEEDS_HUMAN":
			return task.ErrKeyConflict
		}
		var at time.Time
		if err := tx.Raw("SELECT clock_timestamp()").Row().Scan(&at); err != nil {
			return err
		}
		result.CancelRequestedAt = &at
		result.StateVersion++
		if err := tx.Table("runs").Where("id = ?", id).Updates(map[string]any{
			"cancel_requested_at": at, "state_version": result.StateVersion, "updated_at": at,
		}).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO audit_events
		    (id, run_id, actor_type, actor_id, event_type, state_version)
		    VALUES (gen_random_uuid(), ?::text::uuid, 'user', ?, 'CANCEL_REQUESTED', ?)`,
			id, owner, result.StateVersion).Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return result, err
}

func IsNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }
