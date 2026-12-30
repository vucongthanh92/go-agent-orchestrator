package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Incoming struct{ DB *gorm.DB }

func incomingOwner(ctx context.Context, tx *gorm.DB, source inbox.Source) error {
	var project struct{ ID string }
	if err := tx.Table("projects").Select("id").Where("id=? AND enabled", source.ProjectID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&project).Error; err != nil {
		return ErrForbidden
	}
	m, err := (Team{DB: tx}).Authorize(ctx, source.ProjectID, source.OwnerID, true)
	if err != nil || m.Role != "project_lead" {
		return ErrForbidden
	}
	return nil
}

// RegisterSource is trusted installation configuration, not public registration.
// Existing source bindings are immutable; secrets are never stored in this table.
func (s Incoming) RegisterSource(ctx context.Context, source inbox.Source) error {
	if source.Validate() != nil {
		return inbox.ErrPayload
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := incomingOwner(ctx, tx, source); err != nil {
			return err
		}
		row := source
		row.Secret = nil
		row.Enabled = true
		if err := tx.Table("incoming_sources").Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		var saved inbox.Source
		if err := tx.Table("incoming_sources").Where("id=?", source.ID).Take(&saved).Error; err != nil {
			return inbox.ErrConflict
		}
		if saved.ProjectID != source.ProjectID || saved.OwnerID != source.OwnerID || saved.Provider != source.Provider || saved.Origin != source.Origin || saved.ContainerID != source.ContainerID || !saved.Enabled {
			return inbox.ErrConflict
		}
		return nil
	})
}

// Receive commits delivery deduplication and normalized Inbox revision together.
// It does no external I/O, task creation or model work before acknowledging.
func (s Incoming) Receive(ctx context.Context, sourceID, deliveryID, digest string, change *inbox.Change) error {
	if !inbox.ValidDelivery(deliveryID) || len(digest) != 64 {
		return inbox.ErrPayload
	}
	if change != nil && change.Validate() != nil {
		return inbox.ErrPayload
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var source inbox.Source
		if err := tx.Table("incoming_sources").Where("id=? AND enabled", sourceID).Take(&source).Error; err != nil {
			return ErrForbidden
		}
		if err := incomingOwner(ctx, tx, source); err != nil {
			return err
		}
		// Project/source locks serialize delivery writes, source disable and task conversion.
		if err := tx.Table("incoming_sources").Where("id=? AND enabled", sourceID).Clauses(clause.Locking{Strength: "SHARE"}).Take(&source).Error; err != nil {
			return ErrForbidden
		}
		var saved struct{ Digest string }
		err := tx.Table("incoming_deliveries").Where("source_id=? AND delivery_id=?", sourceID, deliveryID).Take(&saved).Error
		if err == nil {
			if saved.Digest != digest {
				return inbox.ErrConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Table("incoming_deliveries").Create(map[string]any{"source_id": sourceID, "delivery_id": deliveryID, "digest": digest}).Error; err != nil {
			return err
		}
		if change == nil {
			return nil
		}
		return applyInboxChange(tx, sourceID, *change)
	})
}

func applyInboxChange(tx *gorm.DB, sourceID string, change inbox.Change) error {
	revision, raw := change.Snapshot()
	var item inbox.Item
	err := tx.Table("inbox_items").Where("source_id=? AND external_id=?", sourceID, change.ExternalID).Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item = inbox.Item{SourceID: sourceID, ExternalID: change.ExternalID, Revision: revision, UpdatedAt: change.UpdatedAt}
		if err := tx.Table("inbox_items").Omit("id", "snapshot").Create(&item).Error; err != nil {
			return err
		}
		// GORM does not infer defaults for an explicitly omitted string UUID.
		if err := tx.Table("inbox_items").Where("source_id=? AND external_id=?", sourceID, change.ExternalID).Take(&item).Error; err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := tx.Table("inbox_revisions").Clauses(clause.OnConflict{DoNothing: true}).Create(map[string]any{"item_id": item.ID, "revision": revision, "snapshot": gorm.Expr("?::jsonb", string(raw)), "updated_at": change.UpdatedAt}).Error; err != nil {
		return err
	}
	switch {
	case change.UpdatedAt.After(item.UpdatedAt):
		return tx.Table("inbox_items").Where("id=?", item.ID).Updates(map[string]any{"revision": revision, "updated_at": change.UpdatedAt, "needs_sync": false}).Error
	case change.UpdatedAt.Equal(item.UpdatedAt) && revision != item.Revision:
		return tx.Table("inbox_items").Where("id=?", item.ID).Update("needs_sync", true).Error
	}
	return nil
}

func (s Tasks) Inbox(ctx context.Context, project, owner, before string) ([]inbox.Item, error) {
	if _, err := (Team{DB: s.DB}).Authorize(ctx, project, owner, false); err != nil {
		return nil, err
	}
	var rows []struct {
		TaskID, RunID, TaskState, AcceptedRevision string
		ID, SourceID, ExternalID, Revision         string
		UpdatedAt                                  time.Time
		NeedsSync                                  bool
		Snapshot                                   []byte
	}
	q := s.DB.WithContext(ctx).Table("inbox_items i").Select("i.*,r.snapshot,COALESCE(l.task_id::text,'') AS task_id,COALESCE(t.initial_run_id::text,'') AS run_id,COALESCE(run.state,'') AS task_state,COALESCE(l.revision,'') AS accepted_revision").Joins("JOIN incoming_sources s ON s.id=i.source_id").Joins("JOIN inbox_revisions r ON r.item_id=i.id AND r.revision=i.revision").Joins("LEFT JOIN inbox_task_links l ON l.item_id=i.id").Joins("LEFT JOIN task_intake t ON t.task_id=l.task_id").Joins("LEFT JOIN runs run ON run.id=t.initial_run_id").Where("s.project_id=?", project)
	if before != "" {
		q = q.Where("i.id < ?::uuid", before)
	}
	if err := q.Order("i.id DESC").Limit(50).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]inbox.Item, 0, len(rows))
	for _, r := range rows {
		result = append(result, inbox.Item{TaskID: r.TaskID, RunID: r.RunID, TaskState: r.TaskState, AcceptedRevision: r.AcceptedRevision, ID: r.ID, SourceID: r.SourceID, ExternalID: r.ExternalID, Revision: r.Revision, UpdatedAt: r.UpdatedAt, NeedsSync: r.NeedsSync, Snapshot: json.RawMessage(r.Snapshot)})
	}
	return result, nil
}

func (s Tasks) CreateInboxTask(ctx context.Context, project, owner, itemID, revision, key string, input task.Intake) (task.Receipt, error) {
	var receipt task.Receipt
	if len(revision) != 64 || strings.TrimSpace(key) == "" || len(key) > 128 || input.Title != "" || input.Description != "" {
		return receipt, inbox.ErrPayload
	}
	request, _ := json.Marshal([]any{revision, input})
	digest := inbox.Digest(request)
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := (Tasks{DB: tx, TeamAccess: true}).authorizeMutation(tx, ctx, project, owner); err != nil {
			return err
		}
		var item inbox.Item
		if err := tx.Table("inbox_items i").Select("i.*").Joins("JOIN incoming_sources s ON s.id=i.source_id").Where("i.id=? AND s.project_id=?", itemID, project).Take(&item).Error; err != nil {
			return ErrForbidden
		}
		var link struct{ TaskID, Revision, RequestKey, RequestDigest string }
		err := tx.Table("inbox_task_links").Where("item_id=?", item.ID).Take(&link).Error
		if err == nil {
			if link.Revision != revision || link.RequestKey != key || link.RequestDigest != digest {
				return inbox.ErrConflict
			}
			receipt.TaskID = link.TaskID
			receipt.State = "QUEUED"
			return tx.Table("task_intake").Select("initial_run_id").Where("task_id=?", link.TaskID).Row().Scan(&receipt.RunID)
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if item.NeedsSync || item.Revision != revision {
			return inbox.ErrConflict
		}
		var raw []byte
		if err := tx.Table("inbox_revisions").Select("snapshot").Where("item_id=? AND revision=?", item.ID, revision).Row().Scan(&raw); err != nil {
			return err
		}
		var snapshot inbox.Change
		if json.Unmarshal(raw, &snapshot) != nil {
			return inbox.ErrPayload
		}
		if actual, _ := snapshot.Snapshot(); actual != revision {
			return inbox.ErrConflict
		}
		input.Title = snapshot.Title
		input.Description = snapshot.Body
		if strings.TrimSpace(input.Description) == "" {
			input.Description = snapshot.Title
		}
		receipt, err = (Tasks{DB: tx, TeamAccess: true}).Create(ctx, project, owner, "inbox/"+item.ID+"/"+key, input)
		if err != nil {
			return err
		}
		if err := tx.Table("tasks").Where("id=?", receipt.TaskID).Updates(map[string]any{"source": "inbox", "source_revision": revision, "issue_snapshot_ref": "inbox_revision:" + item.ID + ":" + revision}).Error; err != nil {
			return err
		}
		return tx.Table("inbox_task_links").Create(map[string]any{"item_id": item.ID, "revision": revision, "task_id": receipt.TaskID, "request_key": key, "request_digest": digest}).Error
	})
	return receipt, err
}
