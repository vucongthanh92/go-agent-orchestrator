package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s Team) SetSystemPolicy(ctx context.Context, org, actor string, expected int64, config json.RawMessage) (Policy, error) {
	var result Policy
	normalized, err := validateSettings(config, true)
	if err != nil {
		return result, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var organization struct{ ID string }
		if err := tx.Table("organizations").Where("id=? AND archived_at IS NULL", org).Clauses(clause.Locking{Strength: "SHARE"}).Take(&organization).Error; err != nil {
			return ErrForbidden
		}
		var orgRow struct{ ID string }
		if err := tx.Table("organizations").Select("id").Where("id=?", org).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&orgRow).Error; err != nil {
			return err
		}
		var role string
		if err := tx.Table("organization_members").Select("role").Where("org_id=? AND user_id=?", org, actor).Row().Scan(&role); err != nil || role != "admin" {
			return ErrForbidden
		}
		// Lock projects in a deterministic order before checking publication.
		var projects []struct{ ID string }
		if err := tx.Table("projects").Select("id").Where("org_id=?", org).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&projects).Error; err != nil {
			return err
		}
		var publishing int64
		if err := tx.Table("runs").Joins("JOIN projects ON projects.id=runs.project_id").Where("projects.org_id=? AND runs.state='PUBLISHING'", org).Count(&publishing).Error; err != nil {
			return err
		}
		if publishing > 0 {
			return ErrQuota
		}
		var revision int64
		if err := tx.Table("system_settings").Select("COALESCE(MAX(revision),0)").Where("org_id=?", org).Row().Scan(&revision); err != nil {
			return err
		}
		if revision != expected {
			return ErrQuota
		}
		result = Policy{Revision: revision + 1, Digest: fmt.Sprintf("%x", sha256.Sum256(normalized)), Config: normalized}
		if err := tx.Exec("INSERT INTO system_settings(org_id,revision,config_json,digest,created_by) VALUES(?::text::uuid,?,?::jsonb,?,?::text::uuid)", org, result.Revision, string(normalized), result.Digest, actor).Error; err != nil {
			return err
		}
		return tx.Exec(`WITH invalidated AS (
		    UPDATE runs SET state=CASE WHEN worker_id IS NULL THEN 'NEEDS_HUMAN' ELSE state END,
		        cancel_requested_at=CASE WHEN worker_id IS NOT NULL THEN COALESCE(cancel_requested_at,clock_timestamp()) ELSE cancel_requested_at END,
		        state_version=state_version+1,stop_reason='SYSTEM_POLICY_CHANGED',updated_at=clock_timestamp()
		    WHERE project_id IN (SELECT id FROM projects WHERE org_id=?::text::uuid)
		        AND state NOT IN ('MERGED','CANCELLED','FAILED','NEEDS_HUMAN')
		    RETURNING id,state_version)
		    INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
		    SELECT gen_random_uuid(),id,'user',?,'SYSTEM_POLICY_INVALIDATED',state_version FROM invalidated`, org, actor).Error
	})
	return result, err
}
