package postgres

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s Team) RevokeMember(ctx context.Context, project, actor, user string) error {
	if actor == user {
		return ErrForbidden
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var projectRow struct{ ID string }
		if err := tx.Table("projects").Select("id").Where("id=?", project).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&projectRow).Error; err != nil {
			return err
		}
		if err := requireLead(tx, project, actor); err != nil {
			return err
		}
		if err := invalidateMemberRuns(tx, project, user, actor, "MEMBERSHIP_REVOKED"); err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO membership_revocations(project_id,user_id) VALUES(?::text::uuid,?::text::uuid) ON CONFLICT DO NOTHING", project, user).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO team_audit_events(project_id,actor_id,event_type,subject_id) VALUES(?::text::uuid,?::text::uuid,'MEMBERSHIP_REVOKED',?::text::uuid)", project, actor, user).Error
	})
}

func invalidateMemberRuns(tx *gorm.DB, project, user, actor, reason string) error {
	var publishing int64
	if err := tx.Table("runs").Where("project_id=? AND state='PUBLISHING' AND task_id IN(SELECT id FROM tasks WHERE owner_id=?)", project, user).Count(&publishing).Error; err != nil {
		return err
	}
	if publishing > 0 {
		return ErrQuota
	}
	return tx.Exec(`WITH changed AS(
	    UPDATE runs SET state=CASE WHEN worker_id IS NULL THEN 'NEEDS_HUMAN' ELSE state END,
	        cancel_requested_at=CASE WHEN worker_id IS NOT NULL THEN COALESCE(cancel_requested_at,clock_timestamp()) ELSE cancel_requested_at END,
	        state_version=state_version+1,stop_reason=?,updated_at=clock_timestamp()
	    WHERE project_id=?::text::uuid AND task_id IN(SELECT id FROM tasks WHERE owner_id=?::text::uuid)
	        AND state NOT IN('CANCELLED','MERGED','FAILED','NEEDS_HUMAN') RETURNING id,state_version)
	    INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
	    SELECT gen_random_uuid(),id,'user',?,?,state_version FROM changed`, reason, project, user, actor, reason).Error
}
