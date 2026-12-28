package postgres

import (
	"context"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
	"time"
)

type HistoryTask struct {
	ID        string           `json:"id"`
	CreatedAt time.Time        `json:"created_at"`
	Runs      []task.RunStatus `json:"runs" gorm:"-"`
}
type WorkspaceHistory struct {
	Tasks      []HistoryTask `json:"tasks"`
	NextCursor string        `json:"next_cursor"`
}

// History reads retained records for active or archived projects. It grants no mutation.
func (s GitHubOwner) History(ctx context.Context, user, project, before string) (WorkspaceHistory, error) {
	result := WorkspaceHistory{Tasks: []HistoryTask{}}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := lockLifecycle(tx, user, "project", project); err != nil {
			return err
		}
		q := tx.Table("tasks").Select("id,created_at").Where("project_id=?", project)
		if before != "" {
			q = q.Where("id<?::uuid", before)
		}
		if err := q.Order("id DESC").Limit(25).Scan(&result.Tasks).Error; err != nil {
			return err
		}
		for i := range result.Tasks {
			status, err := (Tasks{DB: tx, ProjectReads: true}).TaskStatus(ctx, project, user, result.Tasks[i].ID)
			if err != nil {
				return err
			}
			result.Tasks[i].Runs = status.Runs
		}
		if len(result.Tasks) == 25 {
			result.NextCursor = result.Tasks[len(result.Tasks)-1].ID
		}
		return nil
	})
	return result, err
}
