package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrForbidden = errors.New("access denied")
var ErrQuota = errors.New("quota exceeded or conflicting operation")

type Member struct {
	ProjectID string
	UserID    string
	Role      string
}

type Team struct{ DB *gorm.DB }

func (s Team) Authenticate(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrForbidden
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	var row struct{ UserID string }
	err := s.DB.WithContext(ctx).Table("api_tokens").Select("user_id").
		Where("digest=? AND revoked_at IS NULL AND expires_at>clock_timestamp()", digest).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrForbidden
	}
	return row.UserID, err
}

func (s Team) Authorize(ctx context.Context, project, user string, write bool) (Member, error) {
	var member Member
	if write {
		var active int64
		if err := s.DB.WithContext(ctx).Table("projects").Where("id=? AND archived_at IS NULL", project).Count(&active).Error; err != nil {
			return member, err
		}
		if active != 1 {
			return member, ErrForbidden
		}
	}
	err := s.DB.WithContext(ctx).Table("project_members").
		Where("project_id=? AND user_id=?", project, user).
		Where("NOT EXISTS(SELECT 1 FROM membership_revocations r WHERE r.project_id=project_members.project_id AND r.user_id=project_members.user_id)").Take(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return member, ErrForbidden
	}
	if err != nil {
		return member, err
	}
	if write && member.Role == "viewer" {
		return member, ErrForbidden
	}
	return member, nil
}

type Reservation struct {
	ID           string
	ProjectID    string
	UserID       string
	OperationKey string
	Units        int64
	ActualUnits  *int64
	SettledAt    *time.Time
}

type quotaAccount struct {
	ProjectID     string
	UserID        string
	LimitUnits    int64
	ReservedUnits int64
	UsedUnits     int64
}

// Reserve counts abstract usage units. Monetary costs remain separate.
func (s Team) Reserve(ctx context.Context, project, user, key string, units int64) (Reservation, error) {
	var result Reservation
	if key == "" || units <= 0 {
		return result, ErrQuota
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := (Team{DB: tx}).Authorize(ctx, project, user, true); err != nil {
			return err
		}
		var account quotaAccount
		err := tx.Table("quota_accounts").Where("project_id=? AND user_id=?", project, user).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&account).Error
		if err != nil {
			return err
		}
		err = tx.Table("quota_reservations").Where("project_id=? AND user_id=? AND operation_key=?", project, user, key).Take(&result).Error
		if err == nil {
			if result.Units != units {
				return ErrQuota
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if units > account.LimitUnits-account.ReservedUnits-account.UsedUnits {
			return ErrQuota
		}
		if err := tx.Raw("SELECT gen_random_uuid()::text").Row().Scan(&result.ID); err != nil {
			return err
		}
		result.ProjectID, result.UserID, result.OperationKey, result.Units = project, user, key, units
		if err := tx.Table("quota_reservations").Create(&result).Error; err != nil {
			return err
		}
		return tx.Table("quota_accounts").Where("project_id=? AND user_id=?", project, user).
			Update("reserved_units", account.ReservedUnits+units).Error
	})
	return result, err
}

func (s Team) Settle(ctx context.Context, project, user, id string, actual int64) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var account quotaAccount
		if err := tx.Table("quota_accounts").Where("project_id=? AND user_id=?", project, user).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&account).Error; err != nil {
			return err
		}
		var reservation Reservation
		if err := tx.Table("quota_reservations").Where("id=? AND project_id=? AND user_id=?", id, project, user).Take(&reservation).Error; err != nil {
			return err
		}
		if actual < 0 || actual > reservation.Units {
			return ErrQuota
		}
		if reservation.ActualUnits != nil {
			if *reservation.ActualUnits == actual {
				return nil
			}
			return ErrQuota
		}
		if err := tx.Table("quota_reservations").Where("id=?", id).
			Updates(map[string]any{"actual_units": actual, "settled_at": gorm.Expr("clock_timestamp()")}).Error; err != nil {
			return err
		}
		return tx.Table("quota_accounts").Where("project_id=? AND user_id=?", project, user).
			Updates(map[string]any{"reserved_units": account.ReservedUnits - reservation.Units, "used_units": account.UsedUnits + actual}).Error
	})
}
