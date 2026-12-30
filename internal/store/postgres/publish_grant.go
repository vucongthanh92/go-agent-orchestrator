package postgres

import (
	"context"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
)

func (s GitHubOwner) SavePublishGrant(ctx context.Context, project, user, key string, verified ManualTaskRepository, installationID int64) error {
	if installationID <= 0 || installationID == verified.ReadInstallationID {
		return ErrForbidden
	}
	_, err := s.mutate(ctx, user, key, []any{"publish-grant", project, verified.RepositoryID, installationID}, func(tx *gorm.DB) error {
		if err := uiLead(tx, project, user); err != nil {
			return err
		}
		binding, err := (GitHubOwner{DB: tx}).ManualTaskRepository(ctx, project, user)
		if err != nil {
			return err
		}
		if binding != verified {
			return inbox.ErrConflict
		}
		return nil
	}, func(tx *gorm.DB) (string, error) {
		return project, tx.Exec(`INSERT INTO github_publish_grants(project_id, installation_id) VALUES (?,?)
			ON CONFLICT (project_id) DO UPDATE SET installation_id=excluded.installation_id, verified_at=clock_timestamp()`, project, installationID).Error
	})
	return err
}
