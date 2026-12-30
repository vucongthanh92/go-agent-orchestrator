package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
)

// executionProfileKey holds the profile inside a policy version. Runs and
// approvals already bind that version, so a changed profile needs new approvals.
const executionProfileKey = "execution_profile"

type ExecutionProfile struct {
	Configured bool              `json:"configured"`
	Revision   int64             `json:"revision"`
	Profile    execution.Profile `json:"profile"`
}

func latestPolicy(tx *gorm.DB, project string) (Policy, map[string]json.RawMessage, error) {
	var row struct {
		Revision int64
		Digest   string
		Config   []byte
	}
	config := map[string]json.RawMessage{}
	err := tx.Table("policy_versions").Select("revision,digest,config_json AS config").
		Where("project_id=?", project).Order("revision DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Policy{}, config, nil
	}
	if err != nil {
		return Policy{}, nil, err
	}
	if json.Unmarshal(row.Config, &config) != nil || config == nil {
		return Policy{}, nil, errors.New("stored project policy is not readable")
	}
	return Policy{Revision: row.Revision, Digest: row.Digest, Config: row.Config}, config, nil
}

// ExecutionProfile returns the saved profile, or an inactive default to start from.
func (s GitHubOwner) ExecutionProfile(ctx context.Context, project, user string) (ExecutionProfile, error) {
	var result ExecutionProfile
	binding, err := s.ManualTaskRepository(ctx, project, user)
	if err != nil {
		return result, err
	}
	policy, config, err := latestPolicy(s.DB.WithContext(ctx), project)
	if err != nil {
		return result, err
	}
	result.Revision = policy.Revision
	raw, saved := config[executionProfileKey]
	if !saved {
		result.Profile, err = execution.New(binding.RepositoryID, binding.TargetBranch, execution.Default())
		return result, err
	}
	result.Profile, err = execution.Parse(raw)
	if err == nil && (result.Profile.RepositoryID != binding.RepositoryID || result.Profile.TargetBranch != binding.TargetBranch) {
		err = errors.New("execution profile does not match the linked repository")
	}
	result.Configured = err == nil
	return result, err
}

// SaveExecutionProfile records owner approval of a profile as a new policy
// version. Unfinished runs stop for replanning. Equal settings change nothing.
func (s GitHubOwner) SaveExecutionProfile(ctx context.Context, project, user, key string, expected int64, settings execution.Settings) error {
	_, err := s.mutate(ctx, user, key, []any{"execution-profile", project, expected, settings}, func(tx *gorm.DB) error {
		return uiLead(tx, project, user)
	}, func(tx *gorm.DB) (string, error) {
		binding, err := (GitHubOwner{DB: tx}).ManualTaskRepository(ctx, project, user)
		if err != nil {
			return "", err
		}
		profile, err := execution.New(binding.RepositoryID, binding.TargetBranch, settings)
		if err != nil {
			return "", err
		}
		policy, config, err := latestPolicy(tx, project)
		if err != nil {
			return "", err
		}
		if policy.Revision != expected {
			return "", inbox.ErrConflict
		}
		if config[executionProfileKey], err = json.Marshal(profile); err != nil {
			return "", err
		}
		_, err = replacePolicy(tx, project, user, "EXECUTION_PROFILE_UPDATED", policy, config)
		if errors.Is(err, ErrQuota) {
			return "", inbox.ErrConflict
		}
		return project, err
	})
	return err
}
