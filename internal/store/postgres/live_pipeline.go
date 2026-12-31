package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LivePipeline explicitly opts into the approved synthetic repository workflow.
// Every external submission and completion is fenced in PostgreSQL. Never replay
// a STARTED operation after a crash; existing recovery quarantines its run.
type LivePipeline struct {
	DB       *gorm.DB
	WorkerID string
	Workflow workflow.LiveFixture
	Verifier func(workflow.VerificationObserver) workflow.LiveVerifier
	Assigned func(context.Context, agent.PlanSnapshot) (workflow.LiveFixture, error)
}
type liveSession struct {
	pipeline LivePipeline
	claim    worker.Claim
}

func liveDigest(v any) string {
	data, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func (s liveSession) transaction(ctx context.Context, completing bool, fn func(*gorm.DB) error) error {
	return s.pipeline.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var run struct{ ID string }
		q := tx.Table("runs").Where("id=? AND worker_id=? AND fence_token=? AND lease_until>clock_timestamp()", s.claim.ID, s.pipeline.WorkerID, s.claim.Fence)
		if !completing {
			q = q.Where("state_version=? AND cancel_requested_at IS NULL", s.claim.Version)
		}
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&run).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return worker.ErrLeaseLost
			}
			return err
		}
		return fn(tx)
	})
}
func (s liveSession) reserve(ctx context.Context, key string, p agent.Profile, input string) error {
	return s.transaction(ctx, false, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Table("live_operations").Where("run_id=? AND kind='model'", s.claim.ID).Count(&count).Error; err != nil {
			return err
		}
		limit := int64(6)
		if s.pipeline.Assigned != nil {
			limit = 7
		}
		if count >= limit {
			return errors.New("model call budget exhausted")
		}
		parent := ""
		switch key {
		case "test-author":
			parent = "planner"
		case "reviewer":
			parent = "developer"
		case "reviewer-repair":
			parent = "developer-repair"
		}
		return tx.Exec(`INSERT INTO live_operations(run_id,operation_key,kind,fence_token,profile,input_digest,parent_key,status)
   VALUES(?::text::uuid,?,'model',?,?::jsonb,?,NULLIF(?,''),'STARTED')`, s.claim.ID, key, s.claim.Fence, string(mustLiveJSON(p)), input, parent).Error
	})
}
func mustLiveJSON(v any) []byte { data, _ := json.Marshal(v); return data }
func (s liveSession) complete(ctx context.Context, key string, g agent.Generation, callErr error) error {
	return s.transaction(ctx, true, func(tx *gorm.DB) error {
		status := "STOPPED"
		if callErr != nil {
			status = "FAILED"
		}
		if !g.Stopped {
			status = "QUARANTINED"
		}
		r := tx.Table("live_operations").Where("run_id=? AND operation_key=? AND fence_token=? AND status='STARTED'", s.claim.ID, key, s.claim.Fence).Updates(map[string]any{"status": status, "session_id": g.SessionID, "output_text": g.Text, "reported_usage": gorm.Expr("?::jsonb", string(mustLiveJSON(map[string]any{"tokens": optionalConfig(g.ReportedUsage), "native_retries": g.NativeRetries, "task_plan": s.pipeline.Workflow.TaskPlan, "runtime_binding": s.pipeline.Workflow.RoleBindings[agent.Role(strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(key, s.pipeline.Workflow.OperationPrefix), "-repair"), "-", "_"))]}))), "ended_at": gorm.Expr("clock_timestamp()")})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return worker.ErrLeaseLost
		}
		return nil
	})
}
func (s liveSession) Submitted(ctx context.Context, id string) error {
	return s.transaction(ctx, false, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Table("live_operations").Where("run_id=? AND kind='verifier'", s.claim.ID).Count(&count).Error; err != nil {
			return err
		}
		if count >= 3 {
			return errors.New("verifier budget exhausted")
		}
		return tx.Exec(`INSERT INTO live_operations(run_id,operation_key,kind,fence_token,status) VALUES(?::text::uuid,?,'verifier',?,'STARTED')`, s.claim.ID, id, s.claim.Fence).Error
	})
}
func (s liveSession) Stopped(ctx context.Context, id string, confirmed bool) error {
	return s.transaction(ctx, true, func(tx *gorm.DB) error {
		status := "QUARANTINED"
		if confirmed {
			status = "STOPPED"
		}
		r := tx.Table("live_operations").Where("run_id=? AND operation_key=? AND fence_token=? AND status='STARTED'", s.claim.ID, id, s.claim.Fence).Updates(map[string]any{"status": status, "ended_at": gorm.Expr("clock_timestamp()")})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return worker.ErrLeaseLost
		}
		return nil
	})
}
func (p LivePipeline) Execute(ctx context.Context, claim worker.Claim) (string, error) {
	var request task.Intake
	var row struct {
		TaskID, ProjectID           string
		Payload                     []byte
		BaseSHA, PolicyDigest       string
		ProjectConfig, SystemConfig []byte
	}
	err := p.DB.WithContext(ctx).Raw(`SELECT r.task_id,r.project_id,COALESCE(r.recovery_intake,i.request_payload) AS payload,r.base_sha,v.digest AS policy_digest,v.config_json AS project_config,
 (SELECT config_json FROM system_settings WHERE org_id=projects.org_id ORDER BY revision DESC LIMIT 1) AS system_config
 FROM runs r JOIN task_intake i ON i.task_id=r.task_id JOIN policy_versions v ON v.id=r.policy_version_id JOIN projects ON projects.id=r.project_id WHERE r.id=?::text::uuid`, claim.ID).Scan(&row).Error
	if err != nil {
		return "", err
	}
	if json.Unmarshal(row.Payload, &request) != nil {
		return "NEEDS_HUMAN", nil
	}
	if request.Runtime == "" {
		return (FixturePipeline{DB: p.DB, WorkerID: p.WorkerID}).Execute(ctx, claim)
	}
	if (request.Runtime != "opencode" && request.Runtime != "assigned-cli") || request.FixtureID != "duplicate-credit-v1" || p.Verifier == nil || (p.Workflow.ConfigDigest == "" && request.Runtime != "assigned-cli") {
		return "NEEDS_HUMAN", nil
	}
	w := p.Workflow
	if request.Runtime == "assigned-cli" {
		if p.Assigned == nil {
			return "NEEDS_HUMAN", nil
		}
		snapshot, err := request.AssignmentPlan(row.TaskID, row.ProjectID)
		if err != nil {
			return "NEEDS_HUMAN", nil
		}
		w, err = p.Assigned(ctx, snapshot)
		if err != nil {
			if errors.Is(err, agent.ErrStopUnconfirmed) {
				return "", worker.ErrTerminationUnconfirmed
			}
			return "NEEDS_HUMAN", nil
		}
		plan := snapshot.Plan()
		w.TaskPlan = &plan
	}
	requiredProfiles := []string{"codex-primary", "gemini-assistant"}
	if w.TaskPlan != nil {
		requiredProfiles = w.TaskPlan.RequiredProfiles()
	}
	for index, config := range [][]byte{row.ProjectConfig, row.SystemConfig} {
		if len(config) == 0 {
			if index == 0 {
				return "NEEDS_HUMAN", nil
			}
			continue
		}
		var settings map[string]json.RawMessage
		if json.Unmarshal(config, &settings) != nil {
			return "NEEDS_HUMAN", nil
		}
		if _, ok := settings["enabled_profiles"]; index == 0 && !ok {
			return "NEEDS_HUMAN", nil
		}
		if raw, ok := settings["enabled_profiles"]; ok {
			var profiles []string
			if json.Unmarshal(raw, &profiles) != nil {
				return "NEEDS_HUMAN", nil
			}
			for _, required := range requiredProfiles {
				found := false
				for _, id := range profiles {
					found = found || id == required
				}
				if !found {
					return "NEEDS_HUMAN", nil
				}
			}
		}
	}
	p.Workflow = w
	s := liveSession{p, claim}
	w.OperationPrefix = ""
	w.ConfigDigest = liveDigest([]any{w.ConfigDigest, row.BaseSHA, row.PolicyDigest, json.RawMessage(row.ProjectConfig), optionalConfig(row.SystemConfig)})
	w.ReserveInput = s.reserve
	w.Started = s.started
	w.Complete = s.complete
	w.Verify = p.Verifier(s)
	var b workflow.LiveBundle
	err = s.transaction(ctx, false, func(tx *gorm.DB) error {
		if claim.State == "PLANNING" {
			if err := tx.Exec(`INSERT INTO live_workflows(run_id,config_digest) VALUES(?::text::uuid,?) ON CONFLICT DO NOTHING`, claim.ID, w.ConfigDigest).Error; err != nil {
				return err
			}
		}
		var saved struct {
			ConfigDigest string
			Bundle       []byte
		}
		if err := tx.Table("live_workflows").Where("run_id=?", claim.ID).Take(&saved).Error; err != nil {
			return err
		}
		if saved.ConfigDigest != w.ConfigDigest {
			return errors.New("live configuration changed; renewed run required")
		}
		if err := json.Unmarshal(saved.Bundle, &b); err != nil {
			return err
		}
		var uncertain int64
		if err := tx.Table("live_operations").Where("run_id=? AND status IN('STARTED','QUARANTINED')", claim.ID).Count(&uncertain).Error; err != nil {
			return err
		}
		if uncertain > 0 {
			return worker.ErrTerminationUnconfirmed
		}
		if claim.State != "PLANNING" {
			var count int64
			if err := tx.Table("approvals").Where("run_id=? AND kind='plan' AND decision='approved' AND plan_digest=? AND base_sha=? AND policy_digest=?", claim.ID, b.PlanDigest, row.BaseSHA, row.PolicyDigest).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return errors.New("plan approval unavailable")
			}
			if claim.State == "IMPLEMENTING" {
				if err := tx.Table("approvals").Where("run_id=? AND kind='tests' AND decision='approved' AND plan_digest=? AND tests_digest=? AND base_sha=? AND policy_digest=?", claim.ID, b.PlanDigest, b.TestsDigest, row.BaseSHA, row.PolicyDigest).Count(&count).Error; err != nil {
					return err
				}
				if count == 0 {
					return errors.New("tests approval unavailable")
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, worker.ErrTerminationUnconfirmed) || errors.Is(err, worker.ErrLeaseLost) {
			return "", err
		}
		return "NEEDS_HUMAN", nil
	}
	next := "NEEDS_HUMAN"
	switch claim.State {
	case "PLANNING":
		b, err = w.Plan(ctx)
		next = "WAITING_PLAN_APPROVAL"
	case "TEST_DESIGN":
		b, err = w.Tests(ctx, b, b.PlanDigest)
		next = "WAITING_TEST_APPROVAL"
	case "IMPLEMENTING":
		b, err = w.Implement(ctx, b, b.TestsDigest)
		if b.Verified {
			next = "READY_FOR_PR"
		}
	default:
		return "NEEDS_HUMAN", nil
	}
	if errors.Is(err, workflow.ErrLiveStopUnconfirmed) {
		return "", worker.ErrTerminationUnconfirmed
	}
	if ctx.Err() != nil {
		return "", worker.ErrStoppedAfterCancel
	}
	requested, checkErr := (Leases{DB: p.DB}).CancellationRequested(ctx, p.WorkerID, claim)
	if checkErr != nil {
		return "", checkErr
	}
	if requested {
		return "", worker.ErrStoppedAfterCancel
	}
	if errors.Is(err, worker.ErrLeaseLost) {
		return "", err
	}
	reason := ""
	if err != nil {
		next = "NEEDS_HUMAN"
		reason = "LIVE_WORKFLOW_BLOCKED"
		if errors.Is(err, workflow.ErrInvalidRoleOutput) {
			reason = "INVALID_ROLE_OUTPUT"
		}
	}
	saveErr := s.transaction(ctx, false, func(tx *gorm.DB) error {
		if err := tx.Table("live_workflows").Where("run_id=? AND config_digest=?", claim.ID, w.ConfigDigest).Updates(map[string]any{"bundle": gorm.Expr("?::jsonb", string(mustLiveJSON(b))), "updated_at": gorm.Expr("clock_timestamp()")}).Error; err != nil {
			return err
		}
		values := map[string]any{"stop_reason": gorm.Expr("NULLIF(?,'')", reason)}
		if b.PlanDigest != "" {
			values["plan_digest"] = b.PlanDigest
		}
		if b.TestsDigest != "" {
			values["tests_digest"] = b.TestsDigest
		}
		if b.CandidateDigest != "" {
			values["candidate_sha"] = b.CandidateDigest
		}
		if err := tx.Table("runs").Where("id=?", claim.ID).Updates(values).Error; err != nil {
			return err
		}
		if claim.State == "IMPLEMENTING" {
			passed := err == nil && b.Verified
			if err := tx.Exec(`INSERT INTO run_verifications(run_id,fence_token,candidate_sha,tests_digest,passed,evidence) VALUES(?::text::uuid,?,?,?,?,?::jsonb)
    ON CONFLICT(run_id) DO UPDATE SET fence_token=EXCLUDED.fence_token,candidate_sha=EXCLUDED.candidate_sha,tests_digest=EXCLUDED.tests_digest,passed=EXCLUDED.passed,evidence=EXCLUDED.evidence`, claim.ID, claim.Fence, b.CandidateDigest, b.TestsDigest, passed, string(mustLiveJSON(b))).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO artifacts(id,run_id,kind,storage_ref,sha256,size_bytes) VALUES(gen_random_uuid(),?::text::uuid,'live-verification',?,?,?)`, claim.ID, "postgres:live_workflows/"+claim.ID, liveDigest(b), len(mustLiveJSON(b))).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return next, saveErr
}

// LiveOperations is scoped using the same project authorization as evidence.
func (s Tasks) LiveOperations(ctx context.Context, project, owner, id string) ([]task.RuntimeOperation, error) {
	if _, err := s.RunStatus(ctx, project, owner, id); err != nil {
		return nil, err
	}
	rows := []task.RuntimeOperation{}
	err := s.DB.WithContext(ctx).Table("live_operations").Select("operation_key,kind,profile,input_digest,parent_key,status,session_id,reported_usage,started_at,ended_at").Where("run_id=?", id).Order("started_at,operation_key").Find(&rows).Error
	return rows, err
}

func optionalConfig(data []byte) any {
	if len(data) == 0 {
		return nil
	}
	return json.RawMessage(data)
}

func (s liveSession) started(ctx context.Context, key, id string) error {
	return s.transaction(ctx, true, func(tx *gorm.DB) error {
		r := tx.Table("live_operations").Where("run_id=? AND operation_key=? AND fence_token=? AND status='STARTED' AND (session_id IS NULL OR session_id=?)", s.claim.ID, key, s.claim.Fence, id).Update("session_id", id)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return worker.ErrLeaseLost
		}
		return nil
	})
}
