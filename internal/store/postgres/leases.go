package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"gorm.io/gorm"
)

type Leases struct {
	DB                   *gorm.DB
	EnforceQuota         bool
	ApplianceFixtureOnly bool
	ApplianceCodexOnly   bool
}

func (s Leases) CancellationRequested(ctx context.Context, id string, run worker.Claim) (bool, error) {
	var requested bool
	err := s.DB.WithContext(ctx).Raw(`
	    SELECT EXISTS (SELECT 1 FROM runs WHERE id=?::text::uuid
	    AND worker_id=? AND fence_token=? AND cancel_requested_at IS NOT NULL)`,
		run.ID, id, run.Fence).Row().Scan(&requested)
	return requested, err
}

func (s Leases) ConfirmCancelled(ctx context.Context, id string, run worker.Claim) (bool, error) {
	if s.EnforceQuota {
		var confirmed bool
		err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			confirmed, err = (Leases{DB: tx}).ConfirmCancelled(ctx, id, run)
			if err != nil || !confirmed {
				return err
			}
			return settleDispatch(ctx, tx, run)
		})
		return confirmed, err
	}
	var confirmed bool
	err := s.DB.WithContext(ctx).Raw("SELECT confirm_run_cancelled(?::text::uuid, ?, ?)",
		run.ID, id, run.Fence).Row().Scan(&confirmed)
	return confirmed, err
}

func (s Leases) Claim(ctx context.Context, id string, seconds int) (worker.Claim, bool, error) {
	if s.EnforceQuota {
		var run worker.Claim
		var found bool
		err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended('dispatch-global-limit',0))").Error; err != nil {
				return err
			}
			var active int64
			if err := tx.Table("runs").Where("worker_id IS NOT NULL").Count(&active).Error; err != nil {
				return err
			}
			var limit int64
			if err := tx.Raw(`SELECT COALESCE(MIN(COALESCE((config_json->>'global_concurrency')::int,2)),2)
			    FROM system_settings s WHERE revision=(SELECT MAX(revision) FROM system_settings latest WHERE latest.org_id=s.org_id)`).Row().Scan(&limit); err != nil {
				return err
			}
			if active >= limit {
				return nil
			}
			var err error
			run, found, err = (Leases{DB: tx}).Claim(ctx, id, seconds)
			if err != nil || !found {
				return err
			}
			if s.ApplianceFixtureOnly {
				var fixture bool
				err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM task_intake i JOIN runs r ON r.task_id=i.task_id
					JOIN policy_versions p ON p.id=r.policy_version_id
					WHERE r.id=? AND COALESCE(jsonb_exists(p.config_json->'enabled_profiles','codex-app-server-offline'),false)=? AND COALESCE(r.recovery_intake,i.request_payload)->>'fixture_id'='duplicate-credit-v1'
					AND COALESCE(COALESCE(r.recovery_intake,i.request_payload)->>'runtime','')='')`, run.ID, s.ApplianceCodexOnly).Row().Scan(&fixture)
				if err != nil {
					return err
				}
				if !fixture {
					finished, err := (Leases{DB: tx}).Finish(ctx, id, run, "NEEDS_HUMAN")
					if err != nil {
						return err
					}
					if !finished {
						return worker.ErrLeaseLost
					}
					found = false
					return nil
				}
			}
			var scope struct {
				ProjectID string
				OwnerID   string
			}
			if err := tx.Table("runs").Select("runs.project_id,tasks.owner_id").Joins("JOIN tasks ON tasks.id=runs.task_id").Where("runs.id=?", run.ID).Take(&scope).Error; err != nil {
				return err
			}
			_, err = (Team{DB: tx}).Reserve(ctx, scope.ProjectID, scope.OwnerID, fmt.Sprintf("dispatch/%s/%d", run.ID, run.Fence), 1)
			return err
		})
		if err != nil {
			if found && (errors.Is(err, ErrQuota) || errors.Is(err, ErrForbidden) || errors.Is(err, gorm.ErrRecordNotFound)) {
				stopped := s.DB.WithContext(ctx).Exec(`WITH stopped AS(
				    UPDATE runs SET state='NEEDS_HUMAN',stop_reason='QUOTA_OR_MEMBERSHIP_BLOCKED',
				        state_version=state_version+1,updated_at=clock_timestamp()
				    WHERE id=?::text::uuid AND worker_id IS NULL AND fence_token=?
				        AND state IN('QUEUED','TEST_DESIGN','RETRYING') RETURNING id,state_version)
				    INSERT INTO audit_events(id,run_id,actor_type,actor_id,event_type,state_version)
				    SELECT gen_random_uuid(),id,'worker',?,'DISPATCH_BLOCKED',state_version FROM stopped`, run.ID, run.Fence-1, id)
				if stopped.Error != nil {
					return worker.Claim{}, false, stopped.Error
				}
				return worker.Claim{}, false, nil
			}
			return worker.Claim{}, false, err
		}
		return run, found, nil
	}
	var run worker.Claim
	err := s.DB.WithContext(ctx).Raw(`
		SELECT id::text, state, state_version, fence_token
		FROM claim_run(?, ?)`, id, seconds).Row().
		Scan(&run.ID, &run.State, &run.Version, &run.Fence)
	if errors.Is(err, sql.ErrNoRows) {
		return worker.Claim{}, false, nil
	}
	if err != nil {
		return worker.Claim{}, false, fmt.Errorf("claim run: %w", err)
	}
	return run, true, nil
}

func (s Leases) Renew(ctx context.Context, id string, run worker.Claim, seconds int) (bool, error) {
	var until sql.NullTime
	err := s.DB.WithContext(ctx).Raw(`SELECT renew_run_lease(?::text::uuid, ?, ?, ?)`,
		run.ID, id, run.Fence, seconds).Row().Scan(&until)
	if err != nil {
		return false, fmt.Errorf("renew run lease: %w", err)
	}
	return until.Valid, nil
}

func (s Leases) Finish(ctx context.Context, id string, run worker.Claim, next string) (bool, error) {
	if s.EnforceQuota {
		var finished bool
		err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			finished, err = (Leases{DB: tx}).Finish(ctx, id, run, next)
			if err != nil || !finished {
				return err
			}
			return settleDispatch(ctx, tx, run)
		})
		return finished, err
	}
	var finished bool
	err := s.DB.WithContext(ctx).Raw(`
		SELECT EXISTS (SELECT 1 FROM finish_run_step(?::text::uuid, ?, ?, ?, ?))`,
		run.ID, id, run.Fence, run.Version, next).Row().Scan(&finished)
	if err != nil {
		return false, fmt.Errorf("finish run step: %w", err)
	}
	return finished, nil
}

func settleDispatch(ctx context.Context, db *gorm.DB, run worker.Claim) error {
	var reservation Reservation
	if err := db.Table("quota_reservations").Where("operation_key=?", fmt.Sprintf("dispatch/%s/%d", run.ID, run.Fence)).Take(&reservation).Error; err != nil {
		return err
	}
	return (Team{DB: db}).Settle(ctx, reservation.ProjectID, reservation.UserID, reservation.ID, 1)
}
