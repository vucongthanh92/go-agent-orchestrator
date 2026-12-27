package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type LocalUI struct{ DB *gorm.DB }
type UIPairCode struct {
	Code      string    `json:"pair_code"`
	ProjectID string    `json:"project_id"`
	ExpiresAt time.Time `json:"expires_at"`
}
type UISession struct {
	ProjectID    string    `json:"project_id"`
	UserID       string    `json:"user_id"`
	DisplayName  string    `json:"display_name"`
	Organization string    `json:"organization"`
	Repository   string    `json:"repository"`
	CSRF         string    `json:"csrf_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Token        string    `json:"-"`
}

func uiRandom(n int) (string, error) {
	raw := make([]byte, n)
	_, err := rand.Read(raw)
	return hex.EncodeToString(raw), err
}
func uiLead(tx *gorm.DB, project, user string) error {
	var row struct{ ID string }
	if err := tx.Table("projects").Select("id").Where("id=? AND enabled", project).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
		return ErrForbidden
	}
	return requireLead(tx, project, user)
}

// IssuePairCode is trusted CLI administration; no browser-accessible issuer exists.
func (s LocalUI) IssuePairCode(ctx context.Context, project, user string) (UIPairCode, error) {
	code, err := uiRandom(24)
	if err != nil {
		return UIPairCode{}, err
	}
	result := UIPairCode{Code: code, ProjectID: project}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := uiLead(tx, project, user); err != nil {
			return err
		}
		return tx.Raw("INSERT INTO local_ui_pairings(digest,project_id,user_id,expires_at) VALUES(?,?,?,clock_timestamp()+interval '5 minutes') RETURNING expires_at", inbox.Digest([]byte(code)), project, user).Row().Scan(&result.ExpiresAt)
	})
	return result, err
}
func (s LocalUI) Pair(ctx context.Context, code string) (UISession, error) {
	var session UISession
	if len(code) != 48 {
		return session, ErrForbidden
	}
	token, err := uiRandom(32)
	if err != nil {
		return session, err
	}
	csrf, err := uiRandom(32)
	if err != nil {
		return session, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var pair struct{ ProjectID, UserID string }
		digest := inbox.Digest([]byte(code))
		if err := tx.Table("local_ui_pairings").Where("digest=? AND used_at IS NULL AND expires_at>clock_timestamp()", digest).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&pair).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrForbidden
			}
			return err
		}
		if err := uiLead(tx, pair.ProjectID, pair.UserID); err != nil {
			return err
		}
		if err := tx.Table("local_ui_pairings").Where("digest=?", digest).Update("used_at", gorm.Expr("clock_timestamp()")).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO local_ui_sessions(digest,project_id,user_id,csrf,expires_at) VALUES(?,?,?,?,clock_timestamp()+interval '1 hour')", inbox.Digest([]byte(token)), pair.ProjectID, pair.UserID, csrf).Error
	})
	if err != nil {
		return session, err
	}
	session, err = s.Session(ctx, token)
	session.Token = token
	return session, err
}
func (s LocalUI) Session(ctx context.Context, token string) (UISession, error) {
	var session UISession
	if len(token) != 64 {
		return session, ErrForbidden
	}
	err := s.DB.WithContext(ctx).Table("local_ui_sessions s").Select("s.project_id,s.user_id,s.csrf,s.expires_at,u.display_name,o.name AS organization,p.canonical_url AS repository").Joins("JOIN users u ON u.id=s.user_id").Joins("JOIN projects p ON p.id=s.project_id AND p.enabled").Joins("JOIN organizations o ON o.id=p.org_id").Where("s.digest=? AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp()", inbox.Digest([]byte(token))).Take(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return session, ErrForbidden
	}
	if err != nil {
		return session, err
	}
	if err := requireLead(s.DB.WithContext(ctx), session.ProjectID, session.UserID); err != nil {
		return UISession{}, err
	}
	return session, nil
}
func (s LocalUI) Logout(ctx context.Context, token string) error {
	return s.DB.WithContext(ctx).Table("local_ui_sessions").Where("digest=?", inbox.Digest([]byte(token))).Update("revoked_at", gorm.Expr("clock_timestamp()")).Error
}

type UISource struct {
	ID           string     `json:"id"`
	Provider     string     `json:"provider"`
	Origin       string     `json:"origin"`
	ContainerID  string     `json:"container_id"`
	Enabled      bool       `json:"enabled"`
	Deliveries   int64      `json:"deliveries"`
	LastReceived *time.Time `json:"last_received"`
	ReceiverURL  string     `json:"receiver_url" gorm:"-"`
}

func (s LocalUI) Sources(ctx context.Context, project string) ([]UISource, error) {
	rows := []UISource{}
	err := s.DB.WithContext(ctx).Table("incoming_sources s").Select("s.id,s.provider,s.origin,s.container_id,s.enabled,count(d.delivery_id) AS deliveries,max(d.received_at) AS last_received").Joins("LEFT JOIN incoming_deliveries d ON d.source_id=s.id").Where("s.project_id=?", project).Group("s.id").Order("s.id").Scan(&rows).Error
	return rows, err
}
