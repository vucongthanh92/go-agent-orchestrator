package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrRecoveryBlocked = errors.New("run recovery blocked by state, binding or missing stop proof")
var ErrRecoveryInput = errors.New("invalid recovery action or assignments")

type RunRecoveryRequest struct {
	Action          string                 `json:"action"`
	ExpectedVersion *int64                 `json:"expected_version"`
	Assignments     []agent.RoleAssignment `json:"role_assignments,omitempty"`
}

func (s GitHubOwner) RecoverRun(ctx context.Context, project, user, run, key string, input RunRecoveryRequest) (string, error) {
	if input.ExpectedVersion == nil || *input.ExpectedVersion < 0 {
		return "", ErrRecoveryInput
	}
	switch input.Action {
	case "retry", "cancel":
		if len(input.Assignments) != 0 {
			return "", ErrRecoveryInput
		}
	case "reassign":
		if len(input.Assignments) == 0 {
			return "", ErrRecoveryInput
		}
	default:
		return "", ErrRecoveryInput
	}

	return s.mutate(ctx, user, key, []any{"run-recovery", project, run, input}, func(tx *gorm.DB) error {
		return uiLead(tx, project, user)
	}, func(tx *gorm.DB) (string, error) {
		return recoverOwnedRun(ctx, tx, project, user, run, input)
	})
}

func recoverOwnedRun(ctx context.Context, tx *gorm.DB, project, user, run string, input RunRecoveryRequest) (string, error) {
	var old struct {
		State, Reason, TaskID, PolicyVersionID, BaseSHA string
		StateVersion, FenceToken                        int64
		Held, Confirmed                                 bool
		Payload                                         []byte
	}
	err := scopedRuns(tx, project, user).
		Joins("LEFT JOIN task_intake i ON i.task_id=runs.task_id").
		Joins("JOIN projects p ON p.id=runs.project_id AND p.archived_at IS NULL").
		Joins("JOIN organizations o ON o.id=p.org_id AND o.archived_at IS NULL").
		Select(`runs.state, COALESCE(runs.stop_reason,'') AS reason, runs.task_id, runs.policy_version_id, runs.base_sha,
		    runs.state_version, runs.fence_token, runs.worker_id IS NOT NULL AS held,
		    runs.recovery_stop_confirmed_at IS NOT NULL AS confirmed, COALESCE(runs.recovery_intake,i.request_payload,'{}') AS payload`).
		Where("runs.id=?", run).Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "runs"}}).Take(&old).Error
	if err != nil {
		return "", err
	}
	if old.StateVersion != *input.ExpectedVersion || (old.State != "NEEDS_HUMAN" && old.State != "CANCELLED" && old.State != "FAILED") ||
		((old.Held || old.Reason == "TERMINATION_UNCONFIRMED") && !old.Confirmed) || (old.State == "CANCELLED" && input.Action == "cancel") {
		return "", ErrRecoveryBlocked
	}
	var blocked bool
	err = tx.Raw(`SELECT EXISTS(SELECT 1 FROM publication_operations WHERE run_id=?)
	    OR EXISTS(SELECT 1 FROM runs WHERE recovery_parent_id=?)
	    OR EXISTS(SELECT 1 FROM live_operations WHERE run_id=? AND status IN ('STARTED','QUARANTINED'))
	    OR EXISTS(SELECT 1 FROM steps WHERE run_id=? AND status IN ('STARTED','QUARANTINED'))`, run, run, run, run).Row().Scan(&blocked)
	if err != nil {
		return "", err
	}
	if blocked {
		return "", ErrRecoveryBlocked
	}
	result := run
	if input.Action != "cancel" {
		payload := old.Payload
		if input.Action == "reassign" {
			var intake task.Intake
			if err := json.Unmarshal(payload, &intake); err != nil {
				return "", err
			}
			if reflect.DeepEqual(intake.RoleAssignments, input.Assignments) {
				return "", ErrRecoveryInput
			}
			intake.Runtime = "assigned-cli"
			intake.AssignmentRevision++
			intake.RoleAssignments = input.Assignments
			if !intake.ValidRuntime() {
				return "", ErrRecoveryInput
			}
			payload, err = json.Marshal(intake)
			if err != nil {
				return "", err
			}
		}
		err = tx.Raw(`INSERT INTO runs(id,task_id,project_id,policy_version_id,base_sha,recovery_parent_id,recovery_intake)
		    SELECT gen_random_uuid(),?,?,v.id,?,?,?::jsonb FROM policy_versions v
		    WHERE v.id=? AND NOT EXISTS (SELECT 1 FROM policy_versions n WHERE n.project_id=v.project_id AND n.revision>v.revision)
		    RETURNING id`, old.TaskID, project, old.BaseSHA, run, string(payload), old.PolicyVersionID).Row().Scan(&result)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrRecoveryBlocked
		}
		if err != nil {
			return "", err
		}
	}
	if old.Held {
		if old.FenceToken < 1 {
			return "", ErrRecoveryBlocked
		}
		if err := settleDispatch(ctx, tx, worker.Claim{ID: run, Fence: old.FenceToken - 1}); err != nil {
			return "", err
		}
	}
	updates := map[string]any{"worker_id": nil, "lease_until": nil, "fence_token": gorm.Expr("fence_token+1"),
		"state_version": gorm.Expr("state_version+1"), "updated_at": gorm.Expr("clock_timestamp()")}
	if old.Confirmed {
		updates["stop_reason"] = "TERMINATION_CONFIRMED"
	}
	if input.Action == "cancel" {
		updates["state"] = "CANCELLED"
		updates["cancel_requested_at"] = gorm.Expr("COALESCE(cancel_requested_at,clock_timestamp())")
		updates["cancelled_at"] = gorm.Expr("clock_timestamp()")
	}
	if err := tx.Table("runs").Where("id=?", run).Updates(updates).Error; err != nil {
		return "", err
	}
	if err := tx.Exec(`INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
	    VALUES(gen_random_uuid(),?,'user',?,?,?)`, run, user, "OWNER_RECOVERY_"+input.Action, old.StateVersion+1).Error; err != nil {
		return "", err
	}
	if result != run {
		if err := tx.Exec(`INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
		    VALUES(gen_random_uuid(),?,'user',?,'RECOVERY_RUN_ENQUEUED',0)`, result, user).Error; err != nil {
			return "", err
		}
	}
	return result, nil
}

// ConfirmApplianceStops consumes only trusted RunnerManager stop proof for the
// exact persisted submission. Missing journals keep the old slot and budget held.
func (s Leases) ConfirmApplianceStops(ctx context.Context, workerID string, stopped func(context.Context, string) bool) error {
	type pending struct {
		ID, OperationKey string
		FenceToken       int64
	}
	var jobs []pending
	err := s.DB.WithContext(ctx).Raw(`SELECT r.id,r.fence_token,st.operation_key FROM runs r
	    JOIN steps st ON st.run_id=r.id AND st.status='STARTED'
	    WHERE r.state='NEEDS_HUMAN' AND r.stop_reason='TERMINATION_UNCONFIRMED'
	        AND r.worker_id=? AND r.recovery_stop_confirmed_at IS NULL
	        AND ((st.stage='appliance_base' AND st.operation_key='appliance-base-'||r.id::text)
	          OR (st.stage='appliance_dispatch' AND st.operation_key='appliance-'||r.id::text)
	          OR (st.stage='appliance_codex' AND st.operation_key='appliance-codex-'||r.id::text))
	        AND EXISTS(SELECT 1 FROM quota_reservations q WHERE q.operation_key='dispatch/'||r.id::text||'/'||(r.fence_token-1)::text AND q.settled_at IS NULL)`, workerID).Scan(&jobs).Error
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !stopped(ctx, job.OperationKey) {
			continue
		}
		err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			updated := tx.Exec(`UPDATE runs SET recovery_stop_confirmed_at=clock_timestamp(), state_version=state_version+1,
			    updated_at=clock_timestamp() WHERE id=? AND fence_token=? AND state='NEEDS_HUMAN'
			    AND worker_id=? AND stop_reason='TERMINATION_UNCONFIRMED' AND recovery_stop_confirmed_at IS NULL
			    AND (SELECT count(*) FROM steps WHERE run_id=runs.id AND status IN ('STARTED','QUARANTINED'))=1`, job.ID, job.FenceToken, workerID)
			if updated.Error != nil || updated.RowsAffected == 0 {
				return updated.Error
			}
			step := tx.Exec("UPDATE steps SET status='STOPPED',ended_at=clock_timestamp() WHERE run_id=? AND operation_key=? AND status='STARTED'", job.ID, job.OperationKey)
			if step.Error != nil {
				return step.Error
			}
			if step.RowsAffected != 1 {
				return fmt.Errorf("stop confirmation lost operation %s", job.OperationKey)
			}
			return tx.Exec(`INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
			    SELECT gen_random_uuid(),id,'worker',?,'RUN_STOP_CONFIRMED',state_version FROM runs WHERE id=?`, workerID, job.ID).Error
		})
		if err != nil {
			return err
		}
	}
	return nil
}
