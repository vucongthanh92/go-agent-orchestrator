package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

func (s Tasks) CreateWebhook(ctx context.Context, project, owner, delivery, base string, body []byte, event github.IssueEvent) (task.Receipt, error) {
	var result task.Receipt
	if delivery == "" || len(delivery) > 128 {
		return result, errors.New("invalid delivery ID")
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := (Team{DB: tx}).Authorize(ctx, project, owner, true); err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "webhook/"+delivery).Error; err != nil {
			return err
		}
		var saved struct {
			Digest string
			TaskID string
		}
		err := tx.Table("webhook_deliveries").Where("delivery_id=?", delivery).Take(&saved).Error
		if err == nil {
			if saved.Digest != digest {
				return task.ErrKeyConflict
			}
			result.TaskID = saved.TaskID
			result.State = "QUEUED"
			return tx.Table("task_intake").Select("initial_run_id").Where("task_id=?", saved.TaskID).Row().Scan(&result.RunID)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var canonical string
		if err := tx.Table("projects").Select("canonical_url").Where("id=?", project).Row().Scan(&canonical); err != nil {
			return err
		}
		if canonical != "https://github.com/"+event.Repository.FullName {
			return ErrForbidden
		}
		key := fmt.Sprintf("github/%s/%d/%s/%s", event.Repository.FullName, event.Issue.Number, event.Issue.UpdatedAt, event.Sender.Login)
		result, err = (Tasks{DB: tx, TeamAccess: true}).Create(ctx, project, owner, key, task.Intake{Title: event.Issue.Title, Description: event.Issue.Body, BaseSHA: base})
		if err != nil {
			return err
		}
		return tx.Exec("INSERT INTO webhook_deliveries(delivery_id,digest,task_id) VALUES(?,?,?::text::uuid)", delivery, digest, result.TaskID).Error
	})
	return result, err
}
