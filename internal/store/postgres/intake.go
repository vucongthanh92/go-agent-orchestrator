package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

type Tasks struct{ Pool *pgxpool.Pool }

func (s Tasks) Create(ctx context.Context, project, owner, key string, input task.Intake) (task.Receipt, error) {
	payload, err := json.Marshal(input)
	if err != nil {
		return task.Receipt{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return task.Receipt{}, err
	}
	defer tx.Rollback(ctx)

	var receipt task.Receipt
	err = tx.QueryRow(ctx, `
		WITH identity AS (SELECT gen_random_uuid() AS id)
		INSERT INTO tasks (id, project_id, owner_id, source, request_key,
		    request_digest, source_revision, issue_snapshot_ref)
		SELECT identity.id, p.id, $2::text::uuid, 'manual', $3, $4, $4,
		    'task_intake:' || identity.id::text
		FROM projects p CROSS JOIN identity
		WHERE p.id = $1::text::uuid AND p.enabled
		ON CONFLICT (project_id, owner_id, source, request_key) DO NOTHING
		RETURNING id::text`, project, owner, key, digest).Scan(&receipt.TaskID)
	switch {
	case err == nil:
		err = tx.QueryRow(ctx, `
			INSERT INTO runs (id, task_id, project_id, policy_version_id, base_sha)
			SELECT gen_random_uuid(), $1::text::uuid, p.project_id, p.id, $3
			FROM policy_versions p WHERE p.project_id = $2::text::uuid
			ORDER BY p.revision DESC LIMIT 1
			RETURNING id::text, state`, receipt.TaskID, project, input.BaseSHA).
			Scan(&receipt.RunID, &receipt.State)
		if errors.Is(err, pgx.ErrNoRows) {
			return task.Receipt{}, task.ErrProjectUnavailable
		}
		if err != nil {
			return task.Receipt{}, err
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO task_intake (task_id, initial_run_id, request_payload)
			VALUES ($1::text::uuid, $2::text::uuid, $3::jsonb)`, receipt.TaskID, receipt.RunID, payload); err != nil {
			return task.Receipt{}, err
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO audit_events (id, run_id, actor_type, actor_id, event_type, state_version)
			VALUES (gen_random_uuid(), $1::text::uuid, 'user', $2, 'TASK_ENQUEUED', 0)`, receipt.RunID, owner); err != nil {
			return task.Receipt{}, err
		}
	case errors.Is(err, pgx.ErrNoRows):
		// Read Committed gives this second statement a fresh snapshot after
		// ON CONFLICT waits for a competing transaction to finish.
		var savedDigest string
		err = tx.QueryRow(ctx, `
			SELECT t.id::text, i.initial_run_id::text, t.request_digest
			FROM tasks t JOIN task_intake i ON i.task_id = t.id
			WHERE t.project_id = $1::text::uuid AND t.owner_id = $2::text::uuid
			    AND t.source = 'manual' AND t.request_key = $3`, project, owner, key).
			Scan(&receipt.TaskID, &receipt.RunID, &savedDigest)
		if errors.Is(err, pgx.ErrNoRows) {
			return task.Receipt{}, task.ErrProjectUnavailable
		}
		if err != nil {
			return task.Receipt{}, err
		}
		if savedDigest != digest {
			return task.Receipt{}, task.ErrKeyConflict
		}
		receipt.State = "QUEUED" // Replay the original intake receipt.
	default:
		return task.Receipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return task.Receipt{}, err
	}
	return receipt, nil
}
