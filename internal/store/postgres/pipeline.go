package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FixturePipeline is an explicit deterministic profile for the synthetic
// duplicate-credit fixture. Independent Go checks determine its verdict.
type FixturePipeline struct {
	DB         *gorm.DB
	WorkerID   string
	VerifyBase func(context.Context) error
}

func (p FixturePipeline) Execute(ctx context.Context, claim worker.Claim) (string, error) {
	var projectSettings, systemSettings []byte
	if err := p.DB.WithContext(ctx).Raw(`SELECT policy_versions.config_json,
	    (SELECT config_json FROM system_settings WHERE org_id=projects.org_id ORDER BY revision DESC LIMIT 1)
	    FROM runs JOIN projects ON projects.id=runs.project_id
	    JOIN policy_versions ON policy_versions.id=runs.policy_version_id WHERE runs.id=?::text::uuid`, claim.ID).
		Row().Scan(&projectSettings, &systemSettings); err != nil {
		return "", err
	}
	for _, settings := range [][]byte{projectSettings, systemSettings} {
		if len(settings) == 0 {
			continue
		}
		var parsed map[string]json.RawMessage
		if json.Unmarshal(settings, &parsed) != nil {
			return "NEEDS_HUMAN", nil
		}
		if raw, exists := parsed["enabled_profiles"]; exists {
			var profiles []string
			if json.Unmarshal(raw, &profiles) != nil {
				return "NEEDS_HUMAN", nil
			}
			enabled := false
			for _, profile := range profiles {
				if profile == "fixture" {
					enabled = true
				}
			}
			if !enabled {
				return "NEEDS_HUMAN", nil
			}
		}
	}
	var payload []byte
	if err := p.DB.WithContext(ctx).Raw("SELECT COALESCE(r.recovery_intake,i.request_payload) FROM runs r JOIN task_intake i ON i.task_id=r.task_id WHERE r.id=?", claim.ID).Row().Scan(&payload); err != nil {
		return "", err
	}
	var request task.Intake
	if json.Unmarshal(payload, &request) != nil || request.FixtureID != "duplicate-credit-v1" || request.Runtime != "" {
		return "NEEDS_HUMAN", nil
	}
	plan, tests := workflow.FixtureContract()
	if claim.State == "PLANNING" {
		err := p.DB.WithContext(ctx).Exec(`UPDATE runs SET plan_digest=?
		    WHERE id=?::text::uuid AND worker_id=? AND fence_token=? AND state_version=?
		    AND lease_until>clock_timestamp() AND cancel_requested_at IS NULL`,
			plan, claim.ID, p.WorkerID, claim.Fence, claim.Version)
		if err.Error != nil {
			return "", err.Error
		}
		if err.RowsAffected != 1 {
			return "", worker.ErrLeaseLost
		}
		return "WAITING_PLAN_APPROVAL", nil
	}
	if claim.State == "TEST_DESIGN" {
		verifyBase := p.VerifyBase
		if verifyBase == nil {
			verifyBase = workflow.ProveFixtureBase
		}
		if err := verifyBase(ctx); err != nil {
			if errors.Is(err, worker.ErrTerminationUnconfirmed) || errors.Is(err, worker.ErrStoppedAfterCancel) || errors.Is(err, worker.ErrLeaseLost) {
				return "", err
			}
			return "NEEDS_HUMAN", nil
		}
		result := p.DB.WithContext(ctx).Exec(`UPDATE runs SET tests_digest=?
		    WHERE id=?::text::uuid AND worker_id=? AND fence_token=? AND state_version=?
		    AND lease_until>clock_timestamp() AND cancel_requested_at IS NULL
		    AND plan_digest=? AND EXISTS(SELECT 1 FROM approvals a WHERE a.run_id=runs.id AND a.kind='plan' AND a.decision='approved'
		        AND a.plan_digest=runs.plan_digest AND a.base_sha=runs.base_sha)`,
			tests, claim.ID, p.WorkerID, claim.Fence, claim.Version, plan)
		if result.Error != nil {
			return "", result.Error
		}
		if result.RowsAffected != 1 {
			return "", worker.ErrLeaseLost
		}
		return "WAITING_TEST_APPROVAL", nil
	}
	if claim.State != "IMPLEMENTING" {
		return "NEEDS_HUMAN", nil
	}
	var approvals int64
	if err := p.DB.WithContext(ctx).Table("approvals").Where("run_id=? AND kind='tests' AND decision='approved' AND plan_digest=? AND tests_digest=?", claim.ID, plan, tests).Count(&approvals).Error; err != nil {
		return "", err
	}
	if approvals == 0 {
		return "NEEDS_HUMAN", nil
	}
	report := workflow.Demo(ctx, "success", true)
	if ctx.Err() != nil && report.Stopped {
		return "", worker.ErrStoppedAfterCancel
	}
	passed := report.State == "READY_FOR_PR" && report.Acceptance == tests
	evidence, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	err = p.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var run struct {
			ID           string
			PlanDigest   string
			TestsDigest  string
			StateVersion int64
		}
		if err := tx.Table("runs").Where("id=? AND worker_id=? AND fence_token=? AND state_version=? AND lease_until>clock_timestamp() AND cancel_requested_at IS NULL",
			claim.ID, p.WorkerID, claim.Fence, claim.Version).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&run).Error; err != nil {
			return err
		}
		if run.PlanDigest != plan || run.TestsDigest != tests {
			return errors.New("fixture approval bundle changed")
		}
		if err := tx.Exec(`INSERT INTO run_verifications(run_id,fence_token,candidate_sha,tests_digest,passed,evidence)
		    VALUES(?::text::uuid,?,?,?,?,?::jsonb)
		    ON CONFLICT(run_id) DO UPDATE SET fence_token=EXCLUDED.fence_token,candidate_sha=EXCLUDED.candidate_sha,
		    tests_digest=EXCLUDED.tests_digest,passed=EXCLUDED.passed,evidence=EXCLUDED.evidence`,
			claim.ID, claim.Fence, report.Candidate, tests, passed, string(evidence)).Error; err != nil {
			return err
		}
		for _, check := range report.Checks {
			subject := report.Candidate
			if check.ID == "base" {
				subject = report.Base
			}
			if err := tx.Exec(`INSERT INTO checks(id,run_id,subject_kind,subject_sha,test_bundle_digest,check_id,command_id,exit_code,outcome,duration_ms)
			    VALUES(gen_random_uuid(),?::text::uuid,?,?,?,?,?,?,?,?)`,
				claim.ID, check.ID, subject, check.Acceptance, check.ID, "go-test-frozen-fixture", check.Exit, check.Outcome, check.DurationMS).Error; err != nil {
				return err
			}
		}
		status := "PASS"
		if !passed {
			status = "BLOCKED"
		}
		for _, role := range []string{"planner", "test_author", "developer", "test_executor", "reviewer"} {
			if err := tx.Exec(`INSERT INTO steps(id,run_id,role,stage,attempt,status,runtime,operation_key,started_at,ended_at)
			    VALUES(gen_random_uuid(),?::text::uuid,?,?,1,?,'fixture',?,clock_timestamp(),clock_timestamp())`,
				claim.ID, role, role, status, fmt.Sprintf("%s/%d/%s", claim.ID, claim.Fence, role)).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec(`INSERT INTO artifacts(id,run_id,kind,storage_ref,sha256,size_bytes)
		    VALUES(gen_random_uuid(),?::text::uuid,'verification-report',?,?,?)`, claim.ID, "postgres:run_verifications/"+claim.ID, fmt.Sprintf("%x", sha256.Sum256(evidence)), len(evidence)).Error; err != nil {
			return err
		}
		return tx.Table("runs").Where("id=?", claim.ID).Updates(map[string]any{"candidate_sha": report.Candidate, "stop_reason": gorm.Expr("NULLIF(?,'')", report.Reason)}).Error
	})
	if passed {
		return "READY_FOR_PR", err
	}
	return "NEEDS_HUMAN", err
}
