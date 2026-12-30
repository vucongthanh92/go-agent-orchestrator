package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Usage struct {
	ProjectID     string `json:"project_id"`
	UserID        string `json:"user_id"`
	LimitUnits    int64  `json:"limit_units"`
	ReservedUnits int64  `json:"reserved_units"`
	UsedUnits     int64  `json:"used_units"`
}

func (s Team) Usage(ctx context.Context, project, user string) (Usage, error) {
	var result Usage
	err := s.DB.WithContext(ctx).Table("quota_accounts").Where("project_id=? AND user_id=?", project, user).Take(&result).Error
	return result, err
}

func requireLead(tx *gorm.DB, project, actor string) error {
	var role string
	if err := tx.Table("project_members").Select("role").Where("project_id=? AND user_id=?", project, actor).
		Where("NOT EXISTS(SELECT 1 FROM membership_revocations r WHERE r.project_id=project_members.project_id AND r.user_id=project_members.user_id)").Row().Scan(&role); err != nil {
		return ErrForbidden
	}
	if role != "project_lead" {
		return ErrForbidden
	}
	return nil
}

// SetMember serializes membership changes with a project lock.
func (s Team) SetMember(ctx context.Context, project, actor, user, role string, limit int64) error {
	if role != "project_lead" && role != "developer" && role != "viewer" {
		return ErrForbidden
	}
	if limit < 0 {
		return ErrQuota
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var projectRow struct{ ID string }
		if err := tx.Table("projects").Select("id").Where("id=?", project).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&projectRow).Error; err != nil {
			return err
		}
		if err := requireLead(tx, project, actor); err != nil {
			return err
		}
		if actor == user && role != "project_lead" {
			return ErrForbidden
		}
		if role == "viewer" {
			if err := invalidateMemberRuns(tx, project, user, actor, "MEMBER_READ_ONLY"); err != nil {
				return err
			}
		}
		if err := tx.Exec(`INSERT INTO project_members(project_id,user_id,role) VALUES(?::text::uuid,?::text::uuid,?)
		    ON CONFLICT(project_id,user_id) DO UPDATE SET role=EXCLUDED.role`, project, user, role).Error; err != nil {
			return err
		}
		if err := tx.Table("membership_revocations").Where("project_id=? AND user_id=?", project, user).Delete(&struct{}{}).Error; err != nil {
			return err
		}
		result := tx.Exec(`INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES(?::text::uuid,?::text::uuid,?)
		    ON CONFLICT(project_id,user_id) DO UPDATE SET limit_units=EXCLUDED.limit_units
		    WHERE quota_accounts.used_units+quota_accounts.reserved_units<=EXCLUDED.limit_units`, project, user, limit)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrQuota
		}
		return tx.Exec("INSERT INTO team_audit_events(project_id,actor_id,event_type,subject_id) VALUES(?::text::uuid,?::text::uuid,'MEMBERSHIP_UPDATED',?::text::uuid)", project, actor, user).Error
	})
}

type Policy struct {
	Revision int64           `json:"revision"`
	Digest   string          `json:"digest"`
	Config   json.RawMessage `json:"config"`
}

func (s Team) SetPolicy(ctx context.Context, project, actor string, expected int64, config json.RawMessage) (Policy, error) {
	var result Policy
	normalized, err := validateSettings(config, false)
	if err != nil {
		return result, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var projectRow struct{ ID string }
		if err := tx.Table("projects").Select("id").Where("id=?", project).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&projectRow).Error; err != nil {
			return err
		}
		if err := requireLead(tx, project, actor); err != nil {
			return err
		}
		policy, saved, err := latestPolicy(tx, project)
		if err != nil {
			return err
		}
		if policy.Revision != expected {
			return ErrQuota
		}
		var settings map[string]json.RawMessage
		if err := json.Unmarshal(normalized, &settings); err != nil {
			return err
		}
		// Team settings do not edit the owner's execution profile.
		if profile, ok := saved[executionProfileKey]; ok {
			settings[executionProfileKey] = profile
		}
		result, err = replacePolicy(tx, project, actor, "PROJECT_SETTINGS_UPDATED", Policy{Revision: policy.Revision}, settings)
		return err
	})
	return result, err
}

// replacePolicy appends a policy version and stops work bound to older ones.
// The caller holds the project lock and has authorized the actor. A current
// policy with a digest is returned unchanged when the content is the same.
func replacePolicy(tx *gorm.DB, project, actor, event string, current Policy, config map[string]json.RawMessage) (Policy, error) {
	// PostgreSQL reorders JSON keys. Decode fully so equal content has one digest.
	raw, err := json.Marshal(config)
	if err != nil {
		return Policy{}, err
	}
	var content map[string]any
	if err := json.Unmarshal(raw, &content); err != nil {
		return Policy{}, err
	}
	normalized, err := json.Marshal(content)
	if err != nil {
		return Policy{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(normalized))
	if digest == current.Digest {
		return current, nil
	}
	var publishing int64
	if err := tx.Table("runs").Where("project_id=? AND state='PUBLISHING'", project).Count(&publishing).Error; err != nil {
		return Policy{}, err
	}
	if publishing > 0 {
		return Policy{}, ErrQuota
	}
	if err := tx.Exec("INSERT INTO team_audit_events(project_id,actor_id,event_type) VALUES(?::text::uuid,?::text::uuid,?)", project, actor, event).Error; err != nil {
		return Policy{}, err
	}
	result := Policy{Revision: current.Revision + 1, Digest: digest, Config: normalized}
	if err := tx.Exec(`INSERT INTO policy_versions(id,project_id,revision,config_json,digest,created_by)
	    VALUES(gen_random_uuid(),?::text::uuid,?,?::jsonb,?,?::text::uuid)`, project, result.Revision, string(normalized), digest, actor).Error; err != nil {
		return Policy{}, err
	}
	// Waiting work must be replanned. Active work receives durable cancel
	// intent and keeps its runtime reservation until stop is confirmed.
	err = tx.Exec(`WITH invalidated AS (
	    UPDATE runs SET
	        state=CASE WHEN worker_id IS NULL THEN 'NEEDS_HUMAN' ELSE state END,
	        cancel_requested_at=CASE WHEN worker_id IS NOT NULL THEN COALESCE(cancel_requested_at,clock_timestamp()) ELSE cancel_requested_at END,
	        state_version=state_version+1,stop_reason='POLICY_CHANGED',updated_at=clock_timestamp()
	    WHERE project_id=?::text::uuid AND state NOT IN ('MERGED','CANCELLED','FAILED','NEEDS_HUMAN')
	    RETURNING id,state_version
	)
	INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
	SELECT gen_random_uuid(),id,'user',?,'POLICY_INVALIDATED',state_version FROM invalidated`, project, actor).Error
	return result, err
}

func (s Team) Preferences(ctx context.Context, user string, preferences json.RawMessage) error {
	var parsed struct {
		Notifications *bool `json:"notifications"`
	}
	dec := json.NewDecoder(bytes.NewReader(preferences))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return err
	}
	if parsed.Notifications == nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("expected notifications boolean")
	}
	return s.DB.WithContext(ctx).Exec(`INSERT INTO user_preferences(user_id,notifications)
	    VALUES(?::text::uuid,?) ON CONFLICT(user_id) DO UPDATE SET notifications=EXCLUDED.notifications`, user, *parsed.Notifications).Error
}
