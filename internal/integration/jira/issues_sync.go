package jira

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

func (c *Connections) IssuesPage(ctx context.Context, cloudID string, projectID int64, cursor inbox.SyncCursor) (inbox.SyncBatch, error) {
	var batch inbox.SyncBatch
	credential, ok := c.sites[cloudID]
	if !ok || projectID <= 0 {
		return batch, ErrConnection
	}
	root := "https://api.atlassian.com/ex/jira/" + cloudID + "/rest/api/3"
	var site struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := c.get(ctx, root+"/serverInfo", credential, &site); err != nil {
		return batch, err
	}
	batch.Origin = strings.TrimSuffix(site.BaseURL, "/")
	id := strconv.FormatInt(projectID, 10)
	if !inbox.ValidSourceOrigin("jira", batch.Origin) {
		return batch, ErrConnection
	}
	var project struct {
		ID       string `json:"id"`
		Archived bool   `json:"archived"`
	}
	if err := c.get(ctx, root+"/project/"+id, credential, &project); err != nil {
		return batch, err
	}
	if project.ID != id || project.Archived {
		return batch, ErrConnection
	}
	query := url.Values{"jql": {"project = " + id + " ORDER BY key ASC"}, "maxResults": {"20"}, "fields": {"summary,description,updated,project,status"}}
	if cursor.Token != "" {
		query.Set("nextPageToken", cursor.Token)
	}
	var page struct {
		Issues []issueFields `json:"issues"`
		Next   string        `json:"nextPageToken"`
		Last   bool          `json:"isLast"`
	}
	if err := c.get(ctx, root+"/search/jql?"+query.Encode(), credential, &page); err != nil {
		return batch, err
	}
	if page.Issues == nil || len(page.Issues) > 20 || len(page.Next) > 4096 || (!page.Last && (page.Next == "" || page.Next == cursor.Token)) {
		return batch, inbox.ErrPayload
	}
	for _, issue := range page.Issues {
		change, err := normalizeIssue(issue, batch.Origin, id)
		if err != nil {
			return batch, err
		}
		batch.Changes = append(batch.Changes, *change)
	}
	batch.Next.Token = page.Next
	batch.Done = page.Last
	return batch, nil
}
