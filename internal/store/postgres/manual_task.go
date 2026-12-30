package postgres

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

type ManualTaskRepository struct {
	RepositoryID       int64
	ReadInstallationID int64
	TargetBranch       string
}

func (s GitHubOwner) ManualTaskRepository(ctx context.Context, project, user string) (ManualTaskRepository, error) {
	var binding ManualTaskRepository
	err := s.DB.WithContext(ctx).Table("projects p").
		Select("b.repository_id, b.read_installation_id, p.target_branch").
		Joins("JOIN github_project_bindings b ON b.project_id=p.id AND b.org_id=p.org_id").
		Joins("JOIN organizations o ON o.id=p.org_id AND o.archived_at IS NULL").
		Joins("JOIN organization_members om ON om.org_id=p.org_id AND om.user_id=? AND om.role='admin'", user).
		Joins("JOIN project_members pm ON pm.project_id=p.id AND pm.user_id=? AND pm.role='project_lead'", user).
		Where("p.id=? AND p.enabled AND p.archived_at IS NULL AND p.repo_provider='github'", project).
		Where("NOT EXISTS (SELECT 1 FROM membership_revocations r WHERE r.project_id=p.id AND r.user_id=?)", user).
		Take(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return binding, ErrForbidden
	}
	return binding, err
}

func (s GitHubOwner) CreateVerifiedManualTask(ctx context.Context, project, user, key string, verified ManualTaskRepository, input task.Intake) (task.Receipt, error) {
	var receipt task.Receipt
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := uiLead(tx, project, user); err != nil {
			return err
		}
		current, err := (GitHubOwner{DB: tx}).ManualTaskRepository(ctx, project, user)
		if err != nil {
			return err
		}
		if current != verified {
			return task.ErrProjectUnavailable
		}
		receipt, err = (Tasks{DB: tx, TeamAccess: true}).Create(ctx, project, user, key, input)
		return err
	})
	return receipt, err
}
