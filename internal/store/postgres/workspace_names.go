package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrWorkspaceName = errors.New("name must be trimmed, contain 1-120 UTF-8 bytes and no control characters")
var ErrNameConflict = errors.New("workspace name or request changed; refresh before editing")

type WorkspaceNameReceipt struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Name        string    `json:"name"`
	NameVersion int64     `json:"name_version"`
	ChangedAt   time.Time `json:"changed_at"`
}
type workspaceNameAudit struct {
	ID             string `gorm:"default:gen_random_uuid()"`
	ActorID        string
	RequestKey     string
	RequestDigest  string
	ResourceKind   string
	ResourceID     string
	OrganizationID string
	ProjectID      *string
	BeforeName     string
	AfterName      string
	NameVersion    int64
	ChangedAt      time.Time `gorm:"default:clock_timestamp()"`
}

func (a workspaceNameAudit) receipt() WorkspaceNameReceipt {
	return WorkspaceNameReceipt{ID: a.ResourceID, Kind: a.ResourceKind, Name: a.AfterName, NameVersion: a.NameVersion, ChangedAt: a.ChangedAt}
}
func validWorkspaceName(name string) bool {
	return validName(name) && utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl)
}
func lockNameAdmin(tx *gorm.DB, org, user string) error {
	var row struct{ Role string }
	err := tx.Table("organization_members").Where("org_id=? AND user_id=?", org, user).Clauses(clause.Locking{Strength: "SHARE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if row.Role != "admin" {
		return ErrForbidden
	}
	return nil
}

// RenameWorkspace changes display metadata only. Resource/permission locks, the
// version update, immutable replay receipt and audit commit in one transaction.
func (s GitHubOwner) RenameWorkspace(ctx context.Context, user, key, kind, id, name string, expected int64) (WorkspaceNameReceipt, error) {
	var receipt WorkspaceNameReceipt
	if !validWorkspaceName(name) || expected < 0 || expected == math.MaxInt64 || len(key) == 0 || len(key) > 128 || strings.TrimSpace(key) == "" {
		return receipt, ErrWorkspaceName
	}
	table := ""
	switch kind {
	case "organization":
		table = "organizations"
	case "project":
		table = "projects"
	default:
		return receipt, ErrWorkspaceName
	}
	raw, err := json.Marshal([]any{kind, id, name, expected})
	if err != nil {
		return receipt, err
	}
	digest := inbox.Digest(raw)
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		owner, err := ownerLock(tx)
		if err != nil {
			return err
		}
		if owner.OwnerID == nil || *owner.OwnerID != user {
			return ErrForbidden
		}
		var resource struct {
			ID, OrgID, Name string
			NameVersion     int64
			ArchivedAt      *time.Time
		}
		err = tx.Table(table).Where("id=?", id).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&resource).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		if resource.ArchivedAt != nil {
			return ErrForbidden
		}
		org := resource.OrgID
		if kind == "organization" {
			org = resource.ID
		}
		if err := lockNameAdmin(tx, org, user); err != nil {
			return err
		}
		if kind == "project" {
			if err := requireLead(tx, id, user); err != nil {
				return err
			}
		}
		// Replays also require the current authority; a revoked role cannot reuse a receipt.
		var previous workspaceNameAudit
		err = tx.Table("workspace_name_changes").Where("actor_id=? AND request_key=?", user, key).Take(&previous).Error
		if err == nil {
			if previous.RequestDigest != digest {
				return ErrNameConflict
			}
			receipt = previous.receipt()
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if resource.NameVersion != expected {
			return ErrNameConflict
		}
		update := tx.Table(table).Where("id=? AND name_version=?", id, expected).Updates(map[string]any{"name": name, "name_version": expected + 1})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrNameConflict
		}
		audit := workspaceNameAudit{ActorID: user, RequestKey: key, RequestDigest: digest, ResourceKind: kind, ResourceID: id, OrganizationID: org, BeforeName: resource.Name, AfterName: name, NameVersion: expected + 1}
		if kind == "project" {
			audit.ProjectID = &id
		}
		if err := tx.Table("workspace_name_changes").Clauses(clause.Returning{}).Create(&audit).Error; err != nil {
			return err
		}
		receipt = audit.receipt()
		return nil
	})
	return receipt, err
}
