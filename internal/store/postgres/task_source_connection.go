package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
)

type TaskSourceConnection struct {
	Provider   string    `json:"provider"`
	CloudID    string    `json:"cloud_id,omitempty"`
	ExternalID int64     `json:"external_id"`
	Available  bool      `json:"available"`
	CheckedAt  time.Time `json:"checked_at"`
	Revision   int64     `json:"-"`
}

func (s GitHubOwner) TaskSourceConnections(ctx context.Context, project, user string) ([]TaskSourceConnection, error) {
	if _, err := s.ManualTaskRepository(ctx, project, user); err != nil {
		return nil, err
	}
	rows := []TaskSourceConnection{}
	err := s.DB.WithContext(ctx).Table("task_source_connections").Where("project_id=?", project).Order("provider").Find(&rows).Error
	return rows, err
}

func (s GitHubOwner) SaveTaskSourceConnection(ctx context.Context, project, user, key string, binding ManualTaskRepository, connection TaskSourceConnection) error {
	intent := []any{"task-source", project, connection.Provider, connection.CloudID, connection.ExternalID}
	_, err := s.mutate(ctx, user, key, intent, func(tx *gorm.DB) error {
		return s.confirmTaskSourceBinding(ctx, tx, project, user, binding)
	}, func(tx *gorm.DB) (string, error) {
		if err := tx.Exec(`INSERT INTO task_source_connections(project_id, provider, cloud_id, external_id, available)
			VALUES (?,?,?,?,true) ON CONFLICT (project_id,provider) DO UPDATE SET cloud_id=excluded.cloud_id,
			external_id=excluded.external_id, available=true, checked_at=clock_timestamp(),
			revision=task_source_connections.revision+1`, project, connection.Provider, connection.CloudID, connection.ExternalID).Error; err != nil {
			return "", err
		}
		return project, tx.Exec(`DELETE FROM task_source_sync WHERE project_id=? AND provider=?
			AND (cloud_id<>? OR external_id<>?)`, project, connection.Provider, connection.CloudID, connection.ExternalID).Error
	})
	return err
}

func (s GitHubOwner) TaskSourceConnection(ctx context.Context, project, provider string) (TaskSourceConnection, error) {
	var row TaskSourceConnection
	err := s.DB.WithContext(ctx).Table("task_source_connections").Where("project_id=? AND provider=?", project, provider).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, ErrOnboarding
	}
	return row, err
}

func (s GitHubOwner) RecordTaskSourceCheck(ctx context.Context, project, user string, binding ManualTaskRepository, connection TaskSourceConnection, available bool) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.confirmTaskSourceBinding(ctx, tx, project, user, binding); err != nil {
			return err
		}
		result := tx.Exec(`UPDATE task_source_connections SET available=?,checked_at=clock_timestamp(),revision=revision+1
			WHERE project_id=? AND provider=? AND revision=?`, available, project, connection.Provider, connection.Revision)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return inbox.ErrConflict
		}
		return nil
	})
}

func (s GitHubOwner) confirmTaskSourceBinding(ctx context.Context, tx *gorm.DB, project, user string, expected ManualTaskRepository) error {
	if err := uiLead(tx, project, user); err != nil {
		return err
	}
	binding, err := (GitHubOwner{DB: tx}).ManualTaskRepository(ctx, project, user)
	if err == nil && binding != expected {
		return inbox.ErrConflict
	}
	return err
}
