package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"gorm.io/gorm"
)

type Leases struct{ DB *gorm.DB }

func (s Leases) CancellationRequested(ctx context.Context, id string, run worker.Claim) (bool, error) {
	var requested bool
	err := s.DB.WithContext(ctx).Raw(`
	    SELECT EXISTS (SELECT 1 FROM runs WHERE id=?::text::uuid
	    AND worker_id=? AND fence_token=? AND cancel_requested_at IS NOT NULL)`,
		run.ID, id, run.Fence).Row().Scan(&requested)
	return requested, err
}

func (s Leases) ConfirmCancelled(ctx context.Context, id string, run worker.Claim) (bool, error) {
	var confirmed bool
	err := s.DB.WithContext(ctx).Raw("SELECT confirm_run_cancelled(?::text::uuid, ?, ?)",
		run.ID, id, run.Fence).Row().Scan(&confirmed)
	return confirmed, err
}

func (s Leases) Claim(ctx context.Context, id string, seconds int) (worker.Claim, bool, error) {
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
	var finished bool
	err := s.DB.WithContext(ctx).Raw(`
		SELECT EXISTS (SELECT 1 FROM finish_run_step(?::text::uuid, ?, ?, ?, ?))`,
		run.ID, id, run.Fence, run.Version, next).Row().Scan(&finished)
	if err != nil {
		return false, fmt.Errorf("finish run step: %w", err)
	}
	return finished, nil
}
