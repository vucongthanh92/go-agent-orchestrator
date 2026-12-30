// Package sourcesync pulls external work into the Inbox without dispatching tasks.
package sourcesync

import (
	"context"
	"log/slog"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

type Service struct {
	Store   postgres.GitHubOwner
	GitHub  github.OAuth
	ReadApp *github.RepositoryReader
	Jira    *jira.Connections
}

func (s Service) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Step(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("task source sync checkpoint unavailable")
			}
		}
	}
}

// Step processes at most one batch and never checkpoints a partial fetch.
func (s Service) Step(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	job, err := s.Store.ClaimTaskSourceSync(ctx)
	if err != nil || job.ID == "" {
		return err
	}
	binding, err := s.Store.ManualTaskRepository(ctx, job.ProjectID, job.OwnerID)
	if err == nil {
		var batch inbox.SyncBatch
		batch, err = s.fetch(ctx, job, binding)
		if err == nil {
			err = s.Store.CommitTaskSourceBatch(ctx, job, binding, batch)
		}
	}
	if err != nil && ctx.Err() == nil {
		return s.Store.FailTaskSourceSync(ctx, job, err)
	}
	return err
}

func (s Service) fetch(ctx context.Context, job postgres.TaskSourceSyncJob, binding postgres.ManualTaskRepository) (inbox.SyncBatch, error) {
	if job.Provider == "jira" {
		if s.Jira == nil {
			return inbox.SyncBatch{}, jira.ErrConnection
		}
		return s.Jira.IssuesPage(ctx, job.CloudID, job.ExternalID, job.Cursor())
	}
	if job.Provider != "github" || binding.RepositoryID != job.ExternalID {
		return inbox.SyncBatch{}, inbox.ErrPayload
	}
	if binding.ReadInstallationID > 0 {
		if s.ReadApp == nil {
			return inbox.SyncBatch{}, github.ErrIssuesUnavailable
		}
		return s.ReadApp.IssuesPage(ctx, binding.ReadInstallationID, job.ExternalID, job.Cursor())
	}
	token, err := s.Store.Credential(ctx, job.OwnerID)
	if err != nil {
		return inbox.SyncBatch{}, err
	}
	return s.GitHub.PublicIssuesPage(ctx, token, job.ExternalID, job.Cursor())
}
