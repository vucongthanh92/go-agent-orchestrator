//go:build darwin || linux

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ApplianceDispatch admits the existing deterministic fixture only. The trusted
// worker owns the verifier and gives it one stable attempt identity per run.
type ApplianceDispatch struct {
	DB              *gorm.DB
	WorkerID, Image string
	DeveloperImage  string
	Developer       func(context.Context, string) (string, error)
	Verifier        func(context.Context, string, string) (workflow.LiveCheck, error)
}

func (s ApplianceDispatch) Execute(ctx context.Context, claim worker.Claim) (string, error) {
	if claim.State != "IMPLEMENTING" {
		pipeline := FixturePipeline{DB: s.DB, WorkerID: s.WorkerID, VerifyBase: func(ctx context.Context) error {
			ok, err := s.verify(ctx, claim, true)
			if err == nil && !ok {
				return errors.New("offline base did not prove the expected regression")
			}
			return err
		}}
		return pipeline.Execute(ctx, claim)
	}
	_, err := s.verify(ctx, claim, false)
	return "NEEDS_HUMAN", err
}

func (s ApplianceDispatch) verify(ctx context.Context, claim worker.Claim, base bool) (bool, error) {
	stage, jobID, source := "appliance_dispatch", "appliance-"+claim.ID, workflow.FixtureCandidate()["credit.go"]
	if base {
		stage, jobID, source = "appliance_base", "appliance-base-"+claim.ID, workflow.FixtureBaseSource()
	}
	if !base && s.DeveloperImage != "" {
		source, err := s.develop(ctx, claim)
		if err != nil || source == "" {
			return false, err
		}
		return s.verifySource(ctx, claim, stage, jobID, source, base)
	}
	return s.verifySource(ctx, claim, stage, jobID, source, base)
}

func (s ApplianceDispatch) verifySource(ctx context.Context, claim worker.Claim, stage, jobID, source string, base bool) (bool, error) {
	authorized, err := s.reserveSubmission(ctx, claim, stage, jobID, base)
	if err != nil || !authorized {
		return false, err
	}
	if s.Verifier == nil {
		return false, worker.ErrTerminationUnconfirmed
	}
	result, checkErr := s.Verifier(ctx, jobID, source)
	if !result.Stopped || errors.Is(checkErr, sandbox.ErrAlreadySubmitted) || errors.Is(checkErr, sandbox.ErrStopUnconfirmed) {
		return false, errors.Join(checkErr, worker.ErrTerminationUnconfirmed)
	}
	passed := checkErr == nil && ((!base && result.Passed) || (base && result.Regression))
	status, reason := "FAILED", "OFFLINE_RUNNER_CHECK_FAILED"
	if passed {
		status, reason = "PASS", "OFFLINE_RUNNER_VERIFIED"
	}
	if ctx.Err() != nil {
		status, reason = "STOPPED", "OFFLINE_RUNNER_INTERRUPTED"
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err = s.DB.WithContext(saveCtx).Transaction(func(tx *gorm.DB) error {
		updated := tx.Table("runs").Where("id=? AND worker_id=? AND fence_token=? AND (state_version=? OR (? AND cancel_requested_at IS NOT NULL)) AND lease_until>clock_timestamp()", claim.ID, s.WorkerID, claim.Fence, claim.Version, ctx.Err() != nil).Update("stop_reason", reason)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return worker.ErrLeaseLost
		}
		return tx.Table("steps").Where("operation_key=? AND status='STARTED'", jobID).
			Updates(map[string]any{"status": status, "ended_at": gorm.Expr("clock_timestamp()"), "error_fingerprint": result.OutputDigest}).Error
	})
	if err != nil {
		return false, err
	}
	if ctx.Err() != nil {
		return false, worker.ErrStoppedAfterCancel
	}
	return passed, nil
}

func (s ApplianceDispatch) develop(ctx context.Context, claim worker.Claim) (string, error) {
	const stage = "appliance_codex"
	job := "appliance-codex-" + claim.ID
	allowed, err := s.reserveSubmission(ctx, claim, stage, job, false)
	if err != nil || !allowed {
		return "", err
	}
	if s.Developer == nil {
		return "", worker.ErrTerminationUnconfirmed
	}
	source, err := s.Developer(ctx, job)
	if errors.Is(err, sandbox.ErrAlreadySubmitted) || errors.Is(err, sandbox.ErrStopUnconfirmed) {
		return "", errors.Join(err, worker.ErrTerminationUnconfirmed)
	}
	status := "PASS"
	if err != nil || source == "" {
		status = "FAILED"
	}
	if ctx.Err() != nil {
		status = "STOPPED"
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	updated := s.DB.WithContext(saveCtx).Exec(`WITH owned AS (
	    SELECT id FROM runs WHERE id=? AND worker_id=? AND fence_token=?
	    AND (state_version=? OR (? AND cancel_requested_at IS NOT NULL)) AND lease_until>clock_timestamp() FOR UPDATE
	) UPDATE steps SET status=?,ended_at=clock_timestamp() WHERE operation_key=? AND status='STARTED'
	    AND run_id IN (SELECT id FROM owned)`, claim.ID, s.WorkerID, claim.Fence, claim.Version, ctx.Err() != nil, status, job)
	if updated.Error != nil {
		return "", updated.Error
	}
	if updated.RowsAffected != 1 {
		return "", worker.ErrLeaseLost
	}
	if ctx.Err() != nil {
		return "", worker.ErrStoppedAfterCancel
	}
	if status != "PASS" {
		return "", nil
	}
	return source, nil
}

func (s ApplianceDispatch) reserveSubmission(ctx context.Context, claim worker.Claim, stage, jobID string, base bool) (bool, error) {
	plan, tests := workflow.FixtureContract()
	var authorized bool
	runtime := "docker@" + s.Image
	if s.DeveloperImage != "" {
		runtime += "/codex@" + s.DeveloperImage
	}
	role := "test_executor"
	if stage == "appliance_codex" {
		role = "developer"
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row struct{ ProjectID, OwnerID string }
		query := tx.Table("runs").Select("runs.project_id,tasks.owner_id").
			Joins("JOIN tasks ON tasks.id=runs.task_id").
			Joins("JOIN projects p ON p.id=runs.project_id AND p.enabled AND p.archived_at IS NULL").
			Joins("JOIN organizations o ON o.id=p.org_id AND o.archived_at IS NULL").
			Joins("JOIN policy_versions policy ON policy.id=runs.policy_version_id").
			Joins("JOIN task_intake i ON i.task_id=runs.task_id").
			Where("runs.id=? AND runs.state=? AND runs.worker_id=? AND runs.fence_token=? AND runs.state_version=? AND runs.lease_until>clock_timestamp() AND runs.cancel_requested_at IS NULL", claim.ID, claim.State, s.WorkerID, claim.Fence, claim.Version).
			Where("COALESCE(runs.recovery_intake,i.request_payload)->>'fixture_id'='duplicate-credit-v1' AND COALESCE(COALESCE(runs.recovery_intake,i.request_payload)->>'runtime','')=''").
			Where("COALESCE(jsonb_exists(policy.config_json->'enabled_profiles','fixture'),true)").
			Where("runs.plan_digest=?", plan).
			Where("NOT EXISTS (SELECT 1 FROM policy_versions n WHERE n.project_id=p.id AND n.revision>policy.revision)").
			Where(`EXISTS(SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.actor_id=tasks.owner_id AND a.kind='plan' AND a.decision='approved'
				AND a.base_sha=runs.base_sha AND a.plan_digest=runs.plan_digest AND a.policy_digest=policy.digest)`).
			Where(`EXISTS(SELECT 1 FROM quota_reservations q WHERE q.project_id=runs.project_id AND q.user_id=tasks.owner_id
				AND q.operation_key=? AND q.units=1 AND q.settled_at IS NULL)`, fmt.Sprintf("dispatch/%s/%d", claim.ID, claim.Fence))
		query = query.Where("COALESCE(jsonb_exists(policy.config_json->'enabled_profiles','codex-app-server-offline'),false)=?", s.DeveloperImage != "")
		if !base {
			query = query.Where("runs.tests_digest=?", tests).Where(`EXISTS(SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.actor_id=tasks.owner_id AND a.kind='tests' AND a.decision='approved'
				AND a.base_sha=runs.base_sha AND a.plan_digest=runs.plan_digest AND a.tests_digest=runs.tests_digest AND a.policy_digest=policy.digest)`).Where("EXISTS(SELECT 1 FROM steps proof WHERE proof.run_id=runs.id AND proof.stage='appliance_base' AND proof.status='PASS' AND proof.runtime=?)", runtime)
		}
		if stage == "appliance_dispatch" && s.DeveloperImage != "" {
			query = query.Where("EXISTS(SELECT 1 FROM steps d WHERE d.run_id=runs.id AND d.stage='appliance_codex' AND d.status='PASS' AND d.runtime=?)", runtime)
		}
		err := query.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "runs"}}).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := requireLead(tx, row.ProjectID, row.OwnerID); err != nil {
			if errors.Is(err, ErrForbidden) {
				return nil
			}
			return err
		}
		insert := tx.Exec(`INSERT INTO steps(id,run_id,role,stage,attempt,status,runtime,runtime_session_id,operation_key,started_at)
			VALUES(gen_random_uuid(),?,?,?,1,'STARTED',?,?,?,clock_timestamp())
			ON CONFLICT DO NOTHING`, claim.ID, role, stage, runtime, jobID, jobID)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected != 1 {
			return worker.ErrTerminationUnconfirmed
		}
		authorized = true
		return nil
	})
	return authorized, err
}
