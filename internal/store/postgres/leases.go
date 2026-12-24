package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

type Leases struct{ Pool *pgxpool.Pool }

func (s Leases) Claim(ctx context.Context, id string, seconds int) (worker.Claim, bool, error) {
	var run worker.Claim
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, state, state_version, fence_token
		FROM claim_run($1, $2)`, id, seconds).
		Scan(&run.ID, &run.State, &run.Version, &run.Fence)
	if errors.Is(err, pgx.ErrNoRows) {
		return worker.Claim{}, false, nil
	}
	if err != nil {
		return worker.Claim{}, false, fmt.Errorf("claim run: %w", err)
	}
	return run, true, nil
}

func (s Leases) Renew(ctx context.Context, id string, run worker.Claim, seconds int) (bool, error) {
	var until pgtype.Timestamptz
	err := s.Pool.QueryRow(ctx, `SELECT renew_run_lease($1::text::uuid, $2, $3, $4)`,
		run.ID, id, run.Fence, seconds).Scan(&until)
	if err != nil {
		return false, fmt.Errorf("renew run lease: %w", err)
	}
	return until.Valid, nil
}

func (s Leases) Finish(ctx context.Context, id string, run worker.Claim, next string) (bool, error) {
	var finished bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM finish_run_step($1::text::uuid, $2, $3, $4, $5))`,
		run.ID, id, run.Fence, run.Version, next).Scan(&finished)
	if err != nil {
		return false, fmt.Errorf("finish run step: %w", err)
	}
	return finished, nil
}
