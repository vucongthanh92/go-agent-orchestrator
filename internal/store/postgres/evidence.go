package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

type eventCursor struct {
	At time.Time
	ID string
}

func (s Tasks) Events(ctx context.Context, project, owner, id, cursor string) (task.AuditPage, error) {
	result := task.AuditPage{Events: []task.AuditEvent{}}
	if _, err := s.RunStatus(ctx, project, owner, id); err != nil {
		return result, err
	}
	query := s.DB.WithContext(ctx).Table("audit_events").Select("id,event_type,state_version,created_at").Where("run_id=?", id)
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return result, errors.New("invalid cursor")
		}
		var after eventCursor
		if json.Unmarshal(raw, &after) != nil || after.At.IsZero() || len(after.ID) != 36 {
			return result, errors.New("invalid cursor")
		}
		query = query.Where("(created_at,id)>(?,?::text::uuid)", after.At, after.ID)
	}
	if err := query.Order("created_at,id").Limit(51).Scan(&result.Events).Error; err != nil {
		return result, err
	}
	if len(result.Events) > 50 {
		result.Events = result.Events[:50]
		last := result.Events[49]
		data, _ := json.Marshal(eventCursor{At: last.CreatedAt, ID: last.ID})
		result.Next = base64.RawURLEncoding.EncodeToString(data)
	}
	return result, nil
}

func (s Tasks) Evidence(ctx context.Context, project, owner, id string) (task.Evidence, error) {
	run, err := s.RunStatus(ctx, project, owner, id)
	if err != nil {
		return task.Evidence{}, err
	}
	var result task.Evidence
	if err := s.DB.WithContext(ctx).Table("run_verifications").Select("passed AS current,evidence AS report").Where("run_id=?", id).Take(&result).Error; err != nil {
		return result, err
	}
	switch run.State {
	case "READY_FOR_PR", "PUBLISHING", "PR_CREATED", "HUMAN_REVIEW", "MERGED":
	default:
		result.Current = false
	}
	return result, nil
}

func (s Tasks) Artifacts(ctx context.Context, project, owner, id string) ([]task.Artifact, error) {
	result := []task.Artifact{}
	if _, err := s.RunStatus(ctx, project, owner, id); err != nil {
		return result, err
	}
	err := s.DB.WithContext(ctx).Table("artifacts").Select("id,kind,sha256,size_bytes").Where("run_id=?", id).Order("created_at,id").Limit(100).Scan(&result).Error
	return result, err
}
