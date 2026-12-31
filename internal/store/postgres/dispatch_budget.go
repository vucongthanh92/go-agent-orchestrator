package postgres

import (
	"context"

	"gorm.io/gorm"
)

func (s GitHubOwner) SetDispatchBudget(ctx context.Context, project, user, key string, units int64) error {
	_, err := s.mutate(ctx, user, key, []any{"dispatch-budget", project, units}, func(tx *gorm.DB) error {
		if err := uiLead(tx, project, user); err != nil {
			return err
		}
		_, err := (GitHubOwner{DB: tx}).ManualTaskRepository(ctx, project, user)
		return err
	}, func(tx *gorm.DB) (string, error) {
		return project, (Team{DB: tx}).SetMember(ctx, project, user, user, "project_lead", units)
	})
	return err
}
