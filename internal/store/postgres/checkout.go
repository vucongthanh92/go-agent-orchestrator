package postgres

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"gorm.io/gorm"
)

// CheckoutSource reads the run's own profile and the task owner's current
// access. A stopped run or an older policy cannot read source.
func (s GitHubOwner) CheckoutSource(ctx context.Context, project, run string) (checkout.Source, error) {
	var row struct {
		UserID, BaseSHA, PolicyDigest string
		Profile                       []byte
	}
	err := scopedRuns(s.DB.WithContext(ctx), project, "").
		Select("tasks.owner_id AS user_id, runs.base_sha, policy_versions.digest AS policy_digest, policy_versions.config_json->'execution_profile' AS profile").
		Where("runs.id=? AND runs.cancel_requested_at IS NULL", run).
		Where("runs.state NOT IN ('PUBLISHING','PR_CREATED','HUMAN_REVIEW','MERGED','NEEDS_HUMAN','CANCELLED','FAILED')").
		Where("policy_versions.config_json->'execution_profile' IS NOT NULL").
		Where("NOT EXISTS (SELECT 1 FROM policy_versions newer WHERE newer.project_id=runs.project_id AND newer.revision>policy_versions.revision)").
		Where("NOT EXISTS (SELECT 1 FROM task_intake i WHERE i.task_id=runs.task_id AND COALESCE(i.request_payload->>'fixture_id','')<>'')").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return checkout.Source{}, checkout.ErrNotReady
	}
	if err != nil {
		return checkout.Source{}, err
	}
	binding, err := s.ManualTaskRepository(ctx, project, row.UserID)
	if err != nil {
		return checkout.Source{}, err
	}
	profile, err := execution.Parse(row.Profile)
	if err != nil {
		return checkout.Source{}, err
	}
	if profile.RepositoryID != binding.RepositoryID || profile.TargetBranch != binding.TargetBranch {
		return checkout.Source{}, checkout.ErrNotReady
	}
	return checkout.Source{
		UserID:             row.UserID,
		RepositoryID:       binding.RepositoryID,
		ReadInstallationID: binding.ReadInstallationID,
		Branch:             binding.TargetBranch,
		BaseSHA:            row.BaseSHA,
		PolicyDigest:       row.PolicyDigest,
		MaxFiles:           profile.Limits.MaxFiles,
		MaxBytes:           profile.Limits.MaxBytes,
	}, nil
}
