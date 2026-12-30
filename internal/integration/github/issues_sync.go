package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

const IssueOrigin = "https://github.com"

func (o OAuth) PublicIssuesPage(ctx context.Context, token string, repoID int64, cursor inbox.SyncCursor) (inbox.SyncBatch, error) {
	repo, err := o.Repository(ctx, token, repoID)
	if err != nil {
		return inbox.SyncBatch{}, err
	}
	return o.issuesPage(ctx, token, repo, cursor)
}

func (r *RepositoryReader) IssuesPage(ctx context.Context, installationID, repoID int64, cursor inbox.SyncCursor) (inbox.SyncBatch, error) {
	repo, token, err := r.app.open(ctx, installationID, repoID, map[string]string{"issues": "read"})
	if err != nil {
		return inbox.SyncBatch{}, err
	}
	return r.app.http.issuesPage(ctx, token, repo, cursor)
}

// Issue numbers are immutable and shared with pull requests. Scanning a bounded
// range avoids offset pagination skipping items when issues change mid-sweep.
func (o OAuth) issuesPage(ctx context.Context, token string, repo PublicRepository, cursor inbox.SyncCursor) (inbox.SyncBatch, error) {
	batch := inbox.SyncBatch{Origin: IssueOrigin, Next: cursor}
	root := "https://api.github.com/repos/" + repo.FullName
	if cursor.Through == 0 {
		var newest []struct {
			Number int64 `json:"number"`
		}
		if err := o.request(ctx, http.MethodGet, root+"/issues?state=all&sort=created&direction=desc&per_page=1", token, nil, &newest); err != nil {
			return batch, err
		}
		if newest == nil || len(newest) > 1 || (len(newest) == 1 && newest[0].Number <= 0) {
			return batch, inbox.ErrPayload
		}
		if len(newest) == 0 {
			batch.Done = true
			return batch, nil
		}
		batch.Next.Through = newest[0].Number
	}
	for i := 0; i < 10 && batch.Next.After < batch.Next.Through; i++ {
		number := batch.Next.After + 1
		var issue issueFields
		err := o.request(ctx, http.MethodGet, fmt.Sprintf("%s/issues/%d", root, number), token, nil, &issue)
		if errors.Is(err, errGitHubNotFound) {
			batch.Next.After = number
			continue
		}
		if err != nil {
			return batch, err
		}
		if issue.Number != number || issue.RepositoryURL != root {
			return batch, inbox.ErrPayload
		}
		if len(issue.PullRequest) == 0 {
			change, err := normalizeIssue(issue, IssueOrigin, repo.FullName)
			if err != nil {
				return batch, err
			}
			batch.Changes = append(batch.Changes, *change)
		}
		batch.Next.After = number
	}
	batch.Done = batch.Next.After == batch.Next.Through
	return batch, nil
}
