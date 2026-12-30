package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OwnerOrganization struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	NameVersion      int64      `json:"name_version"`
	ArchivedAt       *time.Time `json:"archived_at"`
	LifecycleVersion int64      `json:"lifecycle_version"`
}
type OwnerProject struct {
	ID                     string     `json:"id"`
	OrgID                  string     `json:"org_id"`
	Name                   string     `json:"name"`
	NameVersion            int64      `json:"name_version"`
	ArchivedAt             *time.Time `json:"archived_at"`
	LifecycleVersion       int64      `json:"lifecycle_version"`
	Repository             string     `json:"repository"`
	Enabled                bool       `json:"enabled"`
	RepositoryID           *int64     `json:"repository_id"`
	PublishGrantConfigured bool       `json:"publish_grant_configured"`
}
type Onboarding struct {
	Organizations []OwnerOrganization `json:"organizations"`
	Projects      []OwnerProject      `json:"projects"`
}

func (s GitHubOwner) Workspace(ctx context.Context, user string) (Onboarding, error) {
	result := Onboarding{Organizations: []OwnerOrganization{}, Projects: []OwnerProject{}}
	err := s.DB.WithContext(ctx).Table("organizations o").Select("o.id,o.name,o.name_version,o.archived_at,o.lifecycle_version").Joins("JOIN organization_members m ON m.org_id=o.id AND m.user_id=? AND m.role='admin'", user).Order("o.created_at,o.id").Scan(&result.Organizations).Error
	if err != nil {
		return result, err
	}
	err = s.DB.WithContext(ctx).Table("projects p").Select("p.id,p.org_id,p.name,p.name_version,p.archived_at,p.lifecycle_version,p.canonical_url AS repository,p.enabled,b.repository_id,EXISTS(SELECT 1 FROM github_publish_grants g WHERE g.project_id=p.id) AS publish_grant_configured").Joins("JOIN organization_members m ON m.org_id=p.org_id AND m.user_id=? AND m.role='admin'", user).Joins("LEFT JOIN github_project_bindings b ON b.project_id=p.id AND b.org_id=p.org_id").Where("EXISTS(SELECT 1 FROM project_members pm WHERE pm.project_id=p.id AND pm.user_id=? AND pm.role='project_lead') AND NOT EXISTS(SELECT 1 FROM membership_revocations mr WHERE mr.project_id=p.id AND mr.user_id=?)", user, user).Order("p.org_id,p.id").Scan(&result.Projects).Error
	return result, err
}
func orgAdmin(tx *gorm.DB, org, user string) error {
	var active int64
	if err := tx.Table("organizations").Where("id=? AND archived_at IS NULL", org).Count(&active).Error; err != nil {
		return err
	}
	if active != 1 {
		return ErrForbidden
	}
	var n int64
	if err := tx.Table("organization_members").Where("org_id=? AND user_id=? AND role='admin'", org, user).Count(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return ErrForbidden
	}
	return nil
}

// mutate serializes per-owner request keys. Identical retries return the original resource;
// a key reused with changed input conflicts. Its transaction never performs provider I/O.
func (s GitHubOwner) mutate(ctx context.Context, user, key string, input any, authorize func(*gorm.DB) error, apply func(*gorm.DB) (string, error)) (string, error) {
	if key == "" || len(key) > 128 {
		return "", ErrForbidden
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	digest := inbox.Digest(raw)
	var id string
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := ownerLock(tx)
		if err != nil {
			return err
		}
		if row.OwnerID == nil || *row.OwnerID != user {
			return ErrForbidden
		}
		if authorize != nil {
			if err := authorize(tx); err != nil {
				return err
			}
		}
		var old struct{ RequestDigest, ResourceID string }
		err = tx.Table("onboarding_requests").Where("user_id=? AND request_key=?", user, key).Take(&old).Error
		if err == nil {
			if old.RequestDigest != digest {
				return inbox.ErrConflict
			}
			id = old.ResourceID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		id, err = apply(tx)
		if err != nil {
			return err
		}
		return tx.Exec("INSERT INTO onboarding_requests(user_id,request_key,request_digest,resource_id) VALUES(?,?,?,?)", user, key, digest, id).Error
	})
	return id, err
}
func (s GitHubOwner) CreateOrganization(ctx context.Context, user, key, name string) (string, error) {
	if !validName(name) {
		return "", ErrForbidden
	}
	return s.mutate(ctx, user, key, []string{"organization", name}, nil, func(tx *gorm.DB) (string, error) {
		var id string
		if err := tx.Raw("INSERT INTO organizations(id,name) VALUES(gen_random_uuid(),?) RETURNING id::text", name).Row().Scan(&id); err != nil {
			return "", err
		}
		return id, tx.Exec("INSERT INTO organization_members(org_id,user_id,role) VALUES(?,?,'admin')", id, user).Error
	})
}
func (s GitHubOwner) CreateProject(ctx context.Context, user, key, org, name string) (string, error) {
	if !validName(name) {
		return "", ErrForbidden
	}
	return s.mutate(ctx, user, key, []string{"project", org, name}, func(tx *gorm.DB) error { return orgAdmin(tx, org, user) }, func(tx *gorm.DB) (string, error) {
		var id string
		// An unlinked project is disabled and cannot receive work. No pretend repository URL.
		if err := tx.Raw("INSERT INTO projects(id,org_id,name,repo_provider,repo_external_id,canonical_url,target_branch,enabled) SELECT id,?,?, 'pending',id::text,'','',false FROM (SELECT gen_random_uuid() AS id) x RETURNING id::text", org, name).Row().Scan(&id); err != nil {
			return "", err
		}
		if err := tx.Exec("INSERT INTO project_members(project_id,user_id,role) VALUES(?,?,'project_lead')", id, user).Error; err != nil {
			return "", err
		}
		// Dispatch stays blocked until trusted administration sets an explicit budget.
		if err := tx.Exec("INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES(?,?,0)", id, user).Error; err != nil {
			return "", err
		}
		if err := tx.Exec("INSERT INTO policy_versions(id,project_id,revision,config_json,digest,created_by) VALUES(gen_random_uuid(),?,1,'{}'::jsonb,?,?)", id, inbox.Digest([]byte("{}")), user).Error; err != nil {
			return "", err
		}
		return id, nil
	})
}

type repositoryLinkProject struct {
	OrgID, RepoProvider, CanonicalURL string
}

func (s GitHubOwner) AuthorizeRepositoryLink(ctx context.Context, project, user string) error {
	return authorizeRepositoryLink(s.DB.WithContext(ctx), project, user, &repositoryLinkProject{}, false)
}

func authorizeRepositoryLink(tx *gorm.DB, project, user string, row *repositoryLinkProject, lock bool) error {
	query := tx.Table("projects").Where("id=? AND archived_at IS NULL", project)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := query.Take(row).Error; err != nil {
		return ErrForbidden
	}
	if err := orgAdmin(tx, row.OrgID, user); err != nil {
		return err
	}
	return requireLead(tx, project, user)
}

func (s GitHubOwner) LinkRepository(ctx context.Context, user, key, project string, repo gh.PublicRepository, installationID int64) (string, error) {
	if installationID == 0 {
		if err := repo.Validate(); err != nil {
			return "", err
		}
	}
	if installationID < 0 {
		return "", ErrForbidden
	}
	var p repositoryLinkProject
	intent := []any{"repository", project, repo.ID, repo.HTMLURL, repo.DefaultBranch}
	if installationID > 0 {
		intent = append(intent, installationID)
	}
	return s.mutate(ctx, user, key, intent, func(tx *gorm.DB) error {
		return authorizeRepositoryLink(tx, project, user, &p, true)
	}, func(tx *gorm.DB) (string, error) {
		var bindings int64
		if err := tx.Table("github_project_bindings").Where("project_id=? OR (org_id=? AND repository_id=?)", project, p.OrgID, repo.ID).Count(&bindings).Error; err != nil {
			return "", err
		}
		if bindings != 0 {
			return "", inbox.ErrConflict
		}
		if p.RepoProvider == "pending" {
			if err := tx.Exec("UPDATE projects SET repo_provider='github',repo_external_id=?,canonical_url=?,target_branch=?,enabled=true WHERE id=?", strconv.FormatInt(repo.ID, 10), repo.HTMLURL, repo.DefaultBranch, project).Error; err != nil {
				return "", err
			}
		} else if p.RepoProvider != "github" || p.CanonicalURL != repo.HTMLURL {
			return "", inbox.ErrConflict
		}
		// Existing bootstrap projects retain their external ID, branch, policy, quota and runs.
		return project, tx.Exec("INSERT INTO github_project_bindings(project_id,org_id,repository_id,read_installation_id) VALUES(?,?,?,?)", project, p.OrgID, repo.ID, installationID).Error
	})
}
func (s GitHubOwner) Activate(ctx context.Context, token, project string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		session, err := (GitHubOwner{DB: tx, Vault: s.Vault}).Session(ctx, token)
		if err != nil {
			return err
		}
		if err := uiLead(tx, project, session.UserID); err != nil {
			return err
		}
		var p struct{ OrgID string }
		if err := tx.Table("projects").Where("id=?", project).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&p).Error; err != nil {
			return err
		}
		if err := orgAdmin(tx, p.OrgID, session.UserID); err != nil {
			return err
		}
		var n int64
		if err := tx.Table("github_project_bindings").Where("project_id=? AND org_id=?", project, p.OrgID).Count(&n).Error; err != nil {
			return err
		}
		if n != 1 {
			return ErrOnboarding
		}
		return tx.Table("owner_ui_sessions").Where("digest=? AND revoked_at IS NULL AND expires_at>clock_timestamp()", inbox.Digest([]byte(token))).Update("active_project_id", project).Error
	})
}
