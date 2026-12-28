package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GitHubOwner struct {
	DB    *gorm.DB
	Vault *auth.Vault
}
type installation struct {
	OwnerID  *string
	GithubID *int64
}

func ownerLock(tx *gorm.DB) (installation, error) {
	var row installation
	err := tx.Table("local_installation").Where("id=1").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	return row, err
}
func (s GitHubOwner) HasOwner(ctx context.Context) (bool, error) {
	var row installation
	err := s.DB.WithContext(ctx).Table("local_installation").Where("id=1").Take(&row).Error
	return row.OwnerID != nil, err
}

// IssueSetup is a trusted local CLI action. Existing data requires explicit user selection.
func (s GitHubOwner) IssueSetup(ctx context.Context, existing string) (string, error) {
	code, err := uiRandom(24)
	if err != nil {
		return "", err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := ownerLock(tx)
		if err != nil {
			return err
		}
		if row.OwnerID != nil {
			return ErrForbidden
		}
		var count int64
		if err := tx.Table("users").Count(&count).Error; err != nil {
			return err
		}
		if existing == "" && count != 0 {
			return ErrForbidden
		}
		var user any
		if existing != "" {
			var n int64
			if err := tx.Table("users").Where("id=?", existing).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return ErrForbidden
			}
			user = existing
		}
		// Issuing a replacement invalidates every outstanding claim.
		if err := tx.Table("owner_setup_codes").Where("used_at IS NULL").Update("used_at", gorm.Expr("clock_timestamp()")).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO owner_setup_codes(digest,existing_user_id,expires_at) VALUES(?,?,clock_timestamp()+interval '10 minutes')", inbox.Digest([]byte(code)), user).Error
	})
	if err != nil {
		return "", err
	}
	return code, nil
}

type LoginStart struct{ State, Browser, Verifier string }

func (s GitHubOwner) Start(ctx context.Context, setup string) (LoginStart, error) {
	var result LoginStart
	var err error
	result.State, err = uiRandom(32)
	if err != nil {
		return result, err
	}
	result.Browser, err = uiRandom(32)
	if err != nil {
		return result, err
	}
	result.Verifier, err = uiRandom(32)
	if err != nil {
		return result, err
	}
	sealed, err := s.Vault.Seal(result.Verifier, "flow:"+inbox.Digest([]byte(result.State)))
	if err != nil {
		return result, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := ownerLock(tx)
		if err != nil {
			return err
		}
		var digest any
		if row.OwnerID == nil {
			if len(setup) != 48 {
				return ErrForbidden
			}
			d := inbox.Digest([]byte(setup))
			var n int64
			if err := tx.Table("owner_setup_codes").Where("digest=? AND used_at IS NULL AND expires_at>clock_timestamp()", d).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return ErrForbidden
			}
			digest = d
		}
		// Expired flows are short-lived credentials; remove them on the next start.
		if err := tx.Where("expires_at<=clock_timestamp()").Table("github_login_flows").Delete(&struct{}{}).Error; err != nil {
			return err
		}
		var active int64
		if err := tx.Table("github_login_flows").Count(&active).Error; err != nil {
			return err
		}
		if active >= 256 {
			return ErrForbidden
		}
		return tx.Exec("INSERT INTO github_login_flows(digest,browser_digest,verifier,setup_digest,expires_at) VALUES(?,?,?,?,clock_timestamp()+interval '5 minutes')", inbox.Digest([]byte(result.State)), inbox.Digest([]byte(result.Browser)), sealed, digest).Error
	})
	return result, err
}

type LoginFlow struct {
	Verifier    string
	SetupDigest *string
}

// Consume commits before any external exchange: ambiguous provider calls are never retried.
func (s GitHubOwner) Consume(ctx context.Context, state, browser string) (LoginFlow, error) {
	var flow LoginFlow
	if len(state) != 64 || len(browser) != 64 {
		return flow, ErrForbidden
	}
	var saved struct {
		Verifier    []byte
		SetupDigest *string
	}
	digest := inbox.Digest([]byte(state))
	res := s.DB.WithContext(ctx).Raw("UPDATE github_login_flows SET used_at=clock_timestamp() WHERE digest=? AND browser_digest=? AND used_at IS NULL AND expires_at>clock_timestamp() RETURNING verifier,setup_digest", digest, inbox.Digest([]byte(browser))).Scan(&saved)
	if res.Error != nil {
		return flow, res.Error
	}
	if res.RowsAffected != 1 {
		return flow, ErrForbidden
	}
	var err error
	flow.Verifier, err = s.Vault.Open(saved.Verifier, "flow:"+digest)
	flow.SetupDigest = saved.SetupDigest
	return flow, err
}

type OwnerSession struct {
	UserID          string    `json:"user_id"`
	DisplayName     string    `json:"display_name"`
	CSRF            string    `json:"csrf_token"`
	ActiveProjectID *string   `json:"active_project_id"`
	ExpiresAt       time.Time `json:"expires_at"`
	Token           string    `json:"-"`
}

func (s GitHubOwner) Finish(ctx context.Context, flow LoginFlow, grant gh.LoginGrant) (OwnerSession, error) {
	var session OwnerSession
	if grant.Identity.ID <= 0 || grant.Token == "" {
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
		row, err := ownerLock(tx)
		if err != nil {
			return err
		}
		var user string
		if row.OwnerID == nil {
			if flow.SetupDigest == nil {
				return ErrForbidden
			}
			var setup struct{ ExistingUserID *string }
			res := tx.Raw("UPDATE owner_setup_codes SET used_at=clock_timestamp() WHERE digest=? AND used_at IS NULL AND expires_at>clock_timestamp() RETURNING existing_user_id", *flow.SetupDigest).Scan(&setup)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrForbidden
			}
			if setup.ExistingUserID != nil {
				user = *setup.ExistingUserID
			} else {
				var n int64
				if err := tx.Table("users").Count(&n).Error; err != nil {
					return err
				}
				if n != 0 {
					return ErrForbidden
				}
				if err := tx.Raw("INSERT INTO users(id,external_subject,display_name) VALUES(gen_random_uuid(),?,?) RETURNING id::text", fmt.Sprintf("github:%d", grant.Identity.ID), grant.Identity.Login).Row().Scan(&user); err != nil {
					return err
				}
			}
			if err := tx.Exec("UPDATE local_installation SET owner_id=?,github_id=? WHERE id=1", user, grant.Identity.ID).Error; err != nil {
				return err
			}
		} else {
			if row.GithubID == nil || *row.GithubID != grant.Identity.ID {
				return ErrForbidden
			}
			user = *row.OwnerID
		}
		sealed, err := s.Vault.Seal(grant.Token, "github:"+user)
		if err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO owner_github_credentials(user_id,token,expires_at) VALUES(?,?,?) ON CONFLICT(user_id) DO UPDATE SET token=EXCLUDED.token,expires_at=EXCLUDED.expires_at", user, sealed, grant.ExpiresAt).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO owner_ui_sessions(digest,user_id,csrf,expires_at) VALUES(?,?,?,clock_timestamp()+interval '1 hour')", inbox.Digest([]byte(token)), user, csrf).Error
	})
	if err != nil {
		return session, err
	}
	session, err = s.Session(ctx, token)
	session.Token = token
	return session, err
}
func (s GitHubOwner) Session(ctx context.Context, token string) (OwnerSession, error) {
	var row OwnerSession
	if len(token) != 64 {
		return row, ErrForbidden
	}
	err := s.DB.WithContext(ctx).Table("owner_ui_sessions s").Select("s.user_id,s.csrf,s.active_project_id,s.expires_at,u.display_name").Joins("JOIN users u ON u.id=s.user_id").Joins("JOIN local_installation i ON i.owner_id=s.user_id AND i.id=1").Where("s.digest=? AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp()", inbox.Digest([]byte(token))).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrForbidden
	}
	return row, err
}
func (s GitHubOwner) Logout(ctx context.Context, token string) error {
	return s.DB.WithContext(ctx).Table("owner_ui_sessions").Where("digest=?", inbox.Digest([]byte(token))).Update("revoked_at", gorm.Expr("clock_timestamp()")).Error
}
func (s GitHubOwner) Credential(ctx context.Context, user string) (string, error) {
	var row struct{ Token []byte }
	err := s.DB.WithContext(ctx).Table("owner_github_credentials c").Select("c.token").Joins("JOIN local_installation i ON i.owner_id=c.user_id AND i.id=1").Where("c.user_id=? AND (c.expires_at IS NULL OR c.expires_at>clock_timestamp())", user).Take(&row).Error
	if err != nil {
		return "", gh.ErrLogin
	}
	return s.Vault.Open(row.Token, "github:"+user)
}
func (s GitHubOwner) InboxSession(ctx context.Context, token string) (UISession, error) {
	owner, err := s.Session(ctx, token)
	if err != nil {
		return UISession{}, err
	}
	if owner.ActiveProjectID == nil {
		return UISession{}, ErrOnboarding
	}
	var row UISession
	err = s.DB.WithContext(ctx).Table("projects p").Select("p.id AS project_id,o.name AS organization,p.canonical_url AS repository").Joins("JOIN organizations o ON o.id=p.org_id").Joins("JOIN github_project_bindings b ON b.project_id=p.id AND b.org_id=p.org_id").Where("p.id=? AND p.enabled", *owner.ActiveProjectID).Take(&row).Error
	if err != nil {
		return UISession{}, ErrOnboarding
	}
	if err := requireLead(s.DB.WithContext(ctx), row.ProjectID, owner.UserID); err != nil {
		return UISession{}, err
	}
	row.UserID = owner.UserID
	row.DisplayName = owner.DisplayName
	row.CSRF = owner.CSRF
	row.ExpiresAt = owner.ExpiresAt
	return row, nil
}

var ErrOnboarding = errors.New("select a linked project in onboarding")

func validName(value string) bool {
	return strings.TrimSpace(value) == value && len(value) > 0 && len(value) <= 120 && !strings.ContainsAny(value, "\n\r\x00")
}
