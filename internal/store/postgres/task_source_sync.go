package postgres

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const taskSourceSyncInterval = 15 * time.Minute

type TaskSourceSyncStatus struct {
	Provider      string     `json:"provider"`
	Periodic      bool       `json:"periodic"`
	Pending       bool       `json:"pending"`
	Running       bool       `json:"running"`
	LastResult    string     `json:"last_result"`
	LastCheckedAt *time.Time `json:"last_checked_at"`
}

type TaskSourceSyncJob struct {
	ID, ProjectID, Provider, CloudID, OwnerID     string
	ExternalID, Fence, CursorAfter, CursorThrough int64
	CursorToken                                   string
}

func (j TaskSourceSyncJob) Cursor() inbox.SyncCursor {
	return inbox.SyncCursor{After: j.CursorAfter, Through: j.CursorThrough, Token: j.CursorToken}
}

func (s GitHubOwner) TaskSourceSyncStatuses(ctx context.Context, project, user string) ([]TaskSourceSyncStatus, error) {
	rows := []TaskSourceSyncStatus{}
	if _, err := s.ManualTaskRepository(ctx, project, user); err != nil {
		return nil, err
	}
	err := s.DB.WithContext(ctx).Table("task_source_sync").
		Select("provider, periodic, requested AS pending, COALESCE(lease_until > clock_timestamp(),false) AS running, last_result, last_checked_at").
		Where("project_id=?", project).Order("provider").Scan(&rows).Error
	return rows, err
}

// ControlTaskSourceSync enqueues a sweep or changes the opt-in schedule. It
// preserves a cooldown and an in-flight cursor when the owner retries a request.
func (s GitHubOwner) ControlTaskSourceSync(ctx context.Context, project, user, provider string, run bool, periodic *bool) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := uiLead(tx, project, user); err != nil {
			return err
		}
		scoped := GitHubOwner{DB: tx}
		if _, err := scoped.ManualTaskRepository(ctx, project, user); err != nil {
			return err
		}
		connection, err := scoped.TaskSourceConnection(ctx, project, provider)
		if err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO task_source_sync(project_id, provider, cloud_id, external_id, requested, periodic)
			VALUES (?,?,?,?,?,COALESCE(?::boolean,false))
			ON CONFLICT(project_id,provider) DO UPDATE SET
			requested=task_source_sync.requested OR excluded.requested,
			periodic=COALESCE(?::boolean,task_source_sync.periodic),
			next_at=CASE WHEN excluded.requested AND task_source_sync.last_result<>'unavailable'
				THEN LEAST(task_source_sync.next_at,clock_timestamp()) ELSE task_source_sync.next_at END`,
			project, provider, connection.CloudID, connection.ExternalID, run, periodic, periodic).Error
	})
}

func (s GitHubOwner) ClaimTaskSourceSync(ctx context.Context) (TaskSourceSyncJob, error) {
	var job TaskSourceSyncJob
	err := s.DB.WithContext(ctx).Raw(`WITH due AS (
		SELECT j.id,i.owner_id FROM task_source_sync j
		JOIN projects p ON p.id=j.project_id AND p.enabled AND p.archived_at IS NULL
		JOIN organizations o ON o.id=p.org_id AND o.archived_at IS NULL
		JOIN local_installation i ON i.id=1
		JOIN organization_members om ON om.org_id=p.org_id AND om.user_id=i.owner_id AND om.role='admin'
		JOIN project_members pm ON pm.project_id=p.id AND pm.user_id=i.owner_id AND pm.role='project_lead'
		WHERE (j.requested OR j.periodic) AND j.next_at<=clock_timestamp()
		AND (j.lease_until IS NULL OR j.lease_until<=clock_timestamp())
		AND NOT EXISTS(SELECT 1 FROM membership_revocations r WHERE r.project_id=p.id AND r.user_id=i.owner_id)
		ORDER BY j.next_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED
	)
	UPDATE task_source_sync j SET fence=j.fence+1, lease_until=clock_timestamp()+interval '60 seconds'
	FROM due WHERE j.id=due.id RETURNING j.*,due.owner_id`).Scan(&job).Error
	return job, err
}

func (s GitHubOwner) CommitTaskSourceBatch(ctx context.Context, job TaskSourceSyncJob, binding ManualTaskRepository, batch inbox.SyncBatch) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.confirmTaskSourceBinding(ctx, tx, job.ProjectID, job.OwnerID, binding); err != nil {
			return err
		}
		var row struct{ SourceID string }
		if err := tx.Table("task_source_sync").Select("COALESCE(source_id::text,'') AS source_id").
			Where("id=? AND fence=? AND lease_until>clock_timestamp()", job.ID, job.Fence).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return inbox.ErrConflict
		} else if err != nil {
			return err
		}
		// Match the webhook binding by its stable project/provider/target tuple.
		// Registration and ingestion share the same project lock.
		var source inbox.Source
		err := tx.Table("incoming_sources").Where("project_id=? AND provider=? AND origin=? AND container_id=?",
			job.ProjectID, job.Provider, batch.Origin, strconv.FormatInt(job.ExternalID, 10)).Take(&source).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && row.SourceID == "" {
			source = inbox.Source{ProjectID: job.ProjectID, OwnerID: job.OwnerID, Provider: job.Provider, Origin: batch.Origin, ContainerID: strconv.FormatInt(job.ExternalID, 10), Enabled: true}
			if err := tx.Raw("SELECT gen_random_uuid()::text").Row().Scan(&source.ID); err != nil {
				return err
			}
			if err := source.Validate(); err != nil {
				return err
			}
			err = tx.Table("incoming_sources").Create(&source).Error
		}
		if err != nil {
			return err
		}
		if !source.Enabled || source.OwnerID != job.OwnerID || (row.SourceID != "" && row.SourceID != source.ID) {
			return inbox.ErrConflict
		}
		for _, change := range batch.Changes {
			if err := change.Validate(); err != nil {
				return err
			}
			if err := applyInboxChange(tx, source.ID, change); err != nil {
				return err
			}
		}
		next, delay, result := batch.Next, time.Duration(0), "progress"
		if batch.Done {
			next, delay, result = inbox.SyncCursor{}, taskSourceSyncInterval, "complete"
		}
		update := tx.Exec(`UPDATE task_source_sync SET source_id=?, cursor_after=?, cursor_through=?, cursor_token=?,
			requested=requested AND NOT ?, lease_until=NULL, next_at=clock_timestamp()+make_interval(secs=>?),
			last_result=?, last_checked_at=clock_timestamp() WHERE id=? AND fence=? AND lease_until>clock_timestamp()`,
			source.ID, next.After, next.Through, next.Token, batch.Done, delay.Seconds(), result, job.ID, job.Fence)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return inbox.ErrConflict
		}
		return nil
	})
}

func (s GitHubOwner) FailTaskSourceSync(ctx context.Context, job TaskSourceSyncJob, failure error) error {
	var hint *inbox.SyncError
	errors.As(failure, &hint)
	var retry time.Time
	reset := false
	if hint != nil {
		retry, reset = hint.RetryAfter, hint.ResetCursor
	}
	return s.DB.WithContext(ctx).Exec(`UPDATE task_source_sync SET lease_until=NULL,
		next_at=GREATEST(clock_timestamp()+interval '1 minute',?::timestamptz),
		cursor_token=CASE WHEN ? THEN '' ELSE cursor_token END, last_result='unavailable', last_checked_at=clock_timestamp()
		WHERE id=? AND fence=? AND lease_until>clock_timestamp()`, retry, reset, job.ID, job.Fence).Error
}
