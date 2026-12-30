package github

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type issueFields struct {
	ID          json.Number     `json:"id"`
	Number      int64           `json:"number"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	State       string          `json:"state"`
	UpdatedAt   time.Time       `json:"updated_at"`
	PullRequest json.RawMessage `json:"pull_request"`

	RepositoryURL string `json:"repository_url"`
}

// InboxIssue normalizes a verified repository webhook without scheduling work.
func InboxIssue(raw []byte, event string, source inbox.Source) (*inbox.Change, error) {
	var v struct {
		Action     string `json:"action"`
		Repository struct {
			ID       json.Number `json:"id"`
			FullName string      `json:"full_name"`
		} `json:"repository"`
		Issue issueFields `json:"issue"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Repository.ID.String() != source.ContainerID || !repositoryName.MatchString(v.Repository.FullName) {
		return nil, inbox.ErrPayload
	}
	if event == "ping" {
		return nil, nil
	}
	if event != "issues" || !slices.Contains([]string{"opened", "edited", "closed", "reopened", "labeled", "unlabeled", "assigned", "unassigned", "locked", "unlocked", "milestoned", "demilestoned"}, v.Action) {
		return nil, inbox.ErrUnsupported
	}
	return normalizeIssue(v.Issue, source.Origin, v.Repository.FullName)
}

func normalizeIssue(issue issueFields, origin, repo string) (*inbox.Change, error) {
	if len(issue.PullRequest) != 0 || issue.Number < 1 {
		return nil, inbox.ErrPayload
	}
	c := inbox.Change{ExternalID: issue.ID.String(), Key: fmt.Sprint(issue.Number), Title: issue.Title, Body: issue.Body, State: issue.State, UpdatedAt: issue.UpdatedAt.UTC(), URL: origin + "/" + repo + "/issues/" + fmt.Sprint(issue.Number)}
	if c.State != "open" && c.State != "closed" {
		return nil, inbox.ErrPayload
	}
	return &c, c.Validate()
}
