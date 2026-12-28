package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrLifecycleConflict = errors.New("workspace lifecycle changed or blocked")
var ErrLifecycleInput = errors.New("valid action, confirmation and expected version required")

type ArchiveBlocker struct {
	Code  string `json:"code"`
	Count int64  `json:"count"`
}
type LifecycleView struct {
	ID               string           `json:"id"`
	Kind             string           `json:"kind"`
	Name             string           `json:"name"`
	LifecycleVersion int64            `json:"lifecycle_version"`
	ArchivedAt       *time.Time       `json:"archived_at"`
	Blockers         []ArchiveBlocker `json:"blockers"`
}
type LifecycleReceipt struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Action           string     `json:"action"`
	LifecycleVersion int64      `json:"lifecycle_version"`
	ArchivedAt       *time.Time `json:"archived_at"`
	ChangedAt        time.Time  `json:"changed_at"`
}
type lifecycleAudit struct {
	ID               string `gorm:"default:gen_random_uuid()"`
	ActorID          string
	RequestKey       string
	RequestDigest    string
	ResourceKind     string
	ResourceID       string
	OrganizationID   string
	ProjectID        *string
	Action           string
	ConfirmedName    string
	LifecycleVersion int64
	ArchivedAt       *time.Time
	ChangedAt        time.Time `gorm:"default:clock_timestamp()"`
}

func (a lifecycleAudit) receipt() LifecycleReceipt {
	return LifecycleReceipt{a.ResourceID, a.ResourceKind, a.Action, a.LifecycleVersion, a.ArchivedAt, a.ChangedAt}
}

type lifecycleTarget struct {
	ID, OrgID, Name, CanonicalURL string
	ArchivedAt                    *time.Time
	LifecycleVersion              int64
}

func (t lifecycleTarget) confirmation() string {
	if t.Name != "" {
		return t.Name
	}
	if t.CanonicalURL != "" {
		return t.CanonicalURL
	}
	return t.ID
}
func lifecycleTable(kind string) string {
	switch kind {
	case "organization":
		return "organizations"
	case "project":
		return "projects"
	}
	return ""
}
func lockLifecycle(tx *gorm.DB, user, kind, id string) (lifecycleTarget, error) {
	var row lifecycleTarget
	table := lifecycleTable(kind)
	if table == "" {
		return row, ErrLifecycleInput
	}
	owner, err := ownerLock(tx)
	if err != nil {
		return row, err
	}
	if owner.OwnerID == nil || *owner.OwnerID != user {
		return row, ErrForbidden
	}
	if kind == "project" {
		var p struct{ OrgID string }
		if err := tx.Table("projects").Select("org_id").Where("id=?", id).Take(&p).Error; err != nil {
			return row, ErrForbidden
		}
		var parent struct{ ID string }
		if err := tx.Table("organizations").Where("id=?", p.OrgID).Clauses(clause.Locking{Strength: "SHARE"}).Take(&parent).Error; err != nil {
			return row, err
		}
	}
	err = tx.Table(table).Where("id=?", id).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, ErrForbidden
	}
	if err != nil {
		return row, err
	}
	org := row.OrgID
	if kind == "organization" {
		org = row.ID
	}
	if err := lockNameAdmin(tx, org, user); err != nil {
		return row, err
	}
	if kind == "project" {
		if err := requireLead(tx, id, user); err != nil {
			return row, err
		}
	}
	return row, nil
}
func lifecycleBlockers(tx *gorm.DB, kind, id string, archived bool) ([]ArchiveBlocker, error) {
	rows := []ArchiveBlocker{}
	if kind == "project" {
		if archived {
			var count int64
			if err := tx.Table("projects p").Joins("JOIN organizations o ON o.id=p.org_id").Where("p.id=? AND o.archived_at IS NOT NULL", id).Count(&count).Error; err != nil {
				return rows, err
			}
			if count > 0 {
				rows = append(rows, ArchiveBlocker{"parent_archived", count})
			}
			return rows, nil
		}
		err := tx.Raw("SELECT * FROM workspace_archive_blockers(?::uuid)", id).Scan(&rows).Error
		return rows, err
	}
	if !archived {
		var count int64
		if err := tx.Table("projects").Where("org_id=? AND archived_at IS NULL", id).Count(&count).Error; err != nil {
			return rows, err
		}
		if count > 0 {
			rows = append(rows, ArchiveBlocker{"active_projects", count})
		}
	}
	return rows, nil
}
func (s GitHubOwner) Lifecycle(ctx context.Context, user, kind, id string) (LifecycleView, error) {
	var result LifecycleView
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := lockLifecycle(tx, user, kind, id)
		if err != nil {
			return err
		}
		blockers, err := lifecycleBlockers(tx, kind, id, r.ArchivedAt != nil)
		result = LifecycleView{r.ID, kind, r.confirmation(), r.LifecycleVersion, r.ArchivedAt, blockers}
		return err
	})
	return result, err
}
func (s GitHubOwner) ChangeLifecycle(ctx context.Context, user, key, kind, id, action, confirmation string, expected int64) (LifecycleReceipt, error) {
	var result LifecycleReceipt
	if lifecycleTable(kind) == "" || (action != "archive" && action != "restore") || confirmation == "" || len(confirmation) > 4096 || expected < 0 || expected == math.MaxInt64 || strings.TrimSpace(key) == "" || len(key) > 128 {
		return result, ErrLifecycleInput
	}
	raw, _ := json.Marshal([]any{kind, id, action, confirmation, expected})
	digest := inbox.Digest(raw)
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r, err := lockLifecycle(tx, user, kind, id)
		if err != nil {
			return err
		}
		var previous lifecycleAudit
		err = tx.Table("workspace_lifecycle_changes").Where("actor_id=? AND request_key=?", user, key).Take(&previous).Error
		if err == nil {
			if previous.RequestDigest != digest {
				return ErrLifecycleConflict
			}
			result = previous.receipt()
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if r.LifecycleVersion != expected || confirmation != r.confirmation() || (action == "archive") == (r.ArchivedAt != nil) {
			return ErrLifecycleConflict
		}
		blockers, err := lifecycleBlockers(tx, kind, id, r.ArchivedAt != nil)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return ErrLifecycleConflict
		}
		var at *time.Time
		if action == "archive" {
			var now time.Time
			if err := tx.Raw("SELECT clock_timestamp()").Row().Scan(&now); err != nil {
				return err
			}
			at = &now
		}
		update := tx.Table(lifecycleTable(kind)).Where("id=? AND lifecycle_version=?", id, expected).Updates(map[string]any{"archived_at": at, "lifecycle_version": expected + 1})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrLifecycleConflict
		}
		org := r.OrgID
		if kind == "organization" {
			org = r.ID
		}
		audit := lifecycleAudit{ActorID: user, RequestKey: key, RequestDigest: digest, ResourceKind: kind, ResourceID: id, OrganizationID: org, Action: action, ConfirmedName: confirmation, LifecycleVersion: expected + 1, ArchivedAt: at}
		if kind == "project" {
			audit.ProjectID = &id
		}
		if err := tx.Table("workspace_lifecycle_changes").Clauses(clause.Returning{}).Create(&audit).Error; err != nil {
			return err
		}
		result = audit.receipt()
		return nil
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "workspace_lifecycle_guard" {
		err = ErrLifecycleConflict
	}
	return result, err
}
