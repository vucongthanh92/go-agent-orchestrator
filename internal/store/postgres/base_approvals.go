package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"gorm.io/gorm"
)

// CheckBaseApprovals accepts only current owner approvals for the pinned base,
// plan and bundle. It shares the checkout guard for policy and access changes.
func (s GitHubOwner) CheckBaseApprovals(ctx context.Context, project, run, baseSHA, policyDigest, profileDigest, planDigest, bundleDigest string) error {
	source, err := s.CheckoutSource(ctx, project, run)
	if err != nil {
		return err
	}
	if baseSHA != source.BaseSHA || policyDigest != source.PolicyDigest || planDigest == "" || bundleDigest == "" {
		return checkout.ErrNotReady
	}
	var row struct{ Profile []byte }
	err = scopedRuns(s.DB.WithContext(ctx), project, source.UserID).
		Select("policy_versions.config_json->'execution_profile' AS profile").
		Where("runs.id=? AND runs.state='RETRYING' AND runs.cancel_requested_at IS NULL", run).
		Where("runs.base_sha=? AND policy_versions.digest=? AND runs.plan_digest=? AND runs.tests_digest=?", baseSHA, policyDigest, planDigest, bundleDigest).
		Where("NOT EXISTS (SELECT 1 FROM policy_versions newer WHERE newer.project_id=runs.project_id AND newer.revision>policy_versions.revision)").
		Where(`EXISTS(SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.actor_id=tasks.owner_id AND a.kind='plan'
			AND a.decision='approved' AND a.base_sha=runs.base_sha AND a.plan_digest=runs.plan_digest AND a.policy_digest=policy_versions.digest)`).
		Where(`EXISTS(SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.actor_id=tasks.owner_id AND a.kind='tests'
			AND a.decision='approved' AND a.base_sha=runs.base_sha AND a.plan_digest=runs.plan_digest AND a.tests_digest=runs.tests_digest AND a.policy_digest=policy_versions.digest)`).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return checkout.ErrNotReady
	}
	if err != nil {
		return err
	}
	profile, err := execution.Parse(row.Profile)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != profileDigest {
		return checkout.ErrNotReady
	}
	return nil
}
