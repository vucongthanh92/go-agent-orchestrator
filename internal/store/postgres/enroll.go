package postgres

import (
	"context"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Enroll is invoked by trusted local administration, not by a coding runtime.
// Its actor must be both an organization admin and a lead on the project.
func (s Team) Enroll(ctx context.Context, project, actor, subject, role string, limit int64, tokenDigest string) (string, error) {
	var user string
	if strings.TrimSpace(subject) == "" || len(subject) > 256 || len(tokenDigest) != 64 {
		return "", ErrForbidden
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var projectRow struct {
			ID    string
			OrgID string
		}
		if err := tx.Table("projects").Select("id,org_id").Where("id=? AND enabled", project).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&projectRow).Error; err != nil {
			return err
		}
		var admins int64
		if err := tx.Table("organization_members").Where("org_id=? AND user_id=? AND role='admin'", projectRow.OrgID, actor).Count(&admins).Error; err != nil {
			return err
		}
		if admins != 1 {
			return ErrForbidden
		}
		if err := requireLead(tx, project, actor); err != nil {
			return err
		}
		if err := tx.Raw(`INSERT INTO users(id,external_subject,display_name) VALUES(gen_random_uuid(),?,?)
		    ON CONFLICT(external_subject) DO UPDATE SET external_subject=EXCLUDED.external_subject RETURNING id::text`, subject, subject).Row().Scan(&user); err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO organization_members(org_id,user_id,role) VALUES(?::text::uuid,?::text::uuid,'member') ON CONFLICT DO NOTHING`, projectRow.OrgID, user).Error; err != nil {
			return err
		}
		if err := (Team{DB: tx}).SetMember(ctx, project, actor, user, role, limit); err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO api_tokens(digest,user_id,expires_at) VALUES(?,?::text::uuid,clock_timestamp()+interval '24 hours')`, tokenDigest, user).Error
	})
	return user, err
}

func (s Team) RevokeToken(ctx context.Context, user, digest string) error {
	return s.DB.WithContext(ctx).Table("api_tokens").Where("digest=? AND user_id=?", digest, user).Update("revoked_at", gorm.Expr("clock_timestamp()")).Error
}
