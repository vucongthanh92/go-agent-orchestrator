package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

type Tasks struct {
	DB           *gorm.DB
	ProjectReads bool
	TeamAccess   bool
}

func (s Tasks) Create(ctx context.Context, project, owner, key string, input task.Intake) (task.Receipt, error) {
	if !input.ValidRuntime() {
		return task.Receipt{}, errors.New("invalid task runtime assignment")
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return task.Receipt{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	var receipt task.Receipt
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.authorizeMutation(tx, ctx, project, owner); err != nil {
			return err
		}
		if input.Runtime == "assigned-cli" && s.TeamAccess {
			m, err := (Team{DB: tx}).Authorize(ctx, project, owner, true)
			if err != nil {
				return err
			}
			if m.Role != "project_lead" {
				return task.ErrAssignmentForbidden
			}
		}
		err = tx.Raw(`
		WITH identity AS (SELECT gen_random_uuid() AS id)
		INSERT INTO tasks (id, project_id, owner_id, source, request_key,
		    request_digest, source_revision, issue_snapshot_ref)
		SELECT identity.id, p.id, ?::text::uuid, 'manual', ?, ?, ?,
		    'task_intake:' || identity.id::text
		FROM projects p CROSS JOIN identity
		WHERE p.id = ?::text::uuid AND p.enabled
		ON CONFLICT (project_id, owner_id, source, request_key) DO NOTHING
		RETURNING id::text`, owner, key, digest, digest, project).Row().Scan(&receipt.TaskID)
		switch {
		case err == nil:
			err = tx.Raw(`
			INSERT INTO runs (id, task_id, project_id, policy_version_id, base_sha)
			SELECT gen_random_uuid(), ?::text::uuid, p.project_id, p.id, ?
			FROM policy_versions p WHERE p.project_id = ?::text::uuid
			ORDER BY p.revision DESC LIMIT 1
			RETURNING id::text, state`, receipt.TaskID, input.BaseSHA, project).Row().
				Scan(&receipt.RunID, &receipt.State)
			if errors.Is(err, sql.ErrNoRows) {
				return task.ErrProjectUnavailable
			}
			if err != nil {
				return err
			}
			if err = tx.Exec(`
			INSERT INTO task_intake (task_id, initial_run_id, request_payload)
			VALUES (?::text::uuid, ?::text::uuid, ?::jsonb)`, receipt.TaskID, receipt.RunID, payload).Error; err != nil {
				return err
			}
			if err = tx.Exec(`
			INSERT INTO audit_events (id, run_id, actor_type, actor_id, event_type, state_version)
			VALUES (gen_random_uuid(), ?::text::uuid, 'user', ?, 'TASK_ENQUEUED', 0)`, receipt.RunID, owner).Error; err != nil {
				return err
			}
		case errors.Is(err, sql.ErrNoRows):
			// Read Committed gives this second statement a fresh snapshot after
			// ON CONFLICT waits for a competing transaction to finish.
			var savedDigest string
			err = tx.Raw(`
			SELECT t.id::text, i.initial_run_id::text, t.request_digest
			FROM tasks t JOIN task_intake i ON i.task_id = t.id
			WHERE t.project_id = ?::text::uuid AND t.owner_id = ?::text::uuid
			    AND t.source = 'manual' AND t.request_key = ?`, project, owner, key).Row().
				Scan(&receipt.TaskID, &receipt.RunID, &savedDigest)
			if errors.Is(err, sql.ErrNoRows) {
				return task.ErrProjectUnavailable
			}
			if err != nil {
				return err
			}
			if savedDigest != digest {
				return task.ErrKeyConflict
			}
			receipt.State = "QUEUED" // Replay the original intake receipt.
		default:
			return err
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return receipt, err
}
