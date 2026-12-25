package postgres

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s Tasks) authorizeMutation(tx *gorm.DB, ctx context.Context, project, owner string) error {
	if !s.TeamAccess {
		return nil
	}
	var row struct{ ID string }
	if err := tx.Table("projects").Select("id").Where("id=?", project).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
		return err
	}
	_, err := (Team{DB: tx}).Authorize(ctx, project, owner, true)
	return err
}
