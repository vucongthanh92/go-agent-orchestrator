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

// InboxIssue normalizes a verified repository webhook without scheduling work.
func InboxIssue(raw []byte, event string, source inbox.Source) (*inbox.Change, error) {
	var v struct {
		Action     string `json:"action"`
		Repository struct {
			ID       json.Number `json:"id"`
			FullName string      `json:"full_name"`
		} `json:"repository"`
		Issue struct {
			ID          json.Number     `json:"id"`
			Number      int64           `json:"number"`
			Title       string          `json:"title"`
			Body        string          `json:"body"`
			State       string          `json:"state"`
			UpdatedAt   time.Time       `json:"updated_at"`
			PullRequest json.RawMessage `json:"pull_request"`
		} `json:"issue"`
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
	if len(v.Issue.PullRequest) != 0 || v.Issue.Number < 1 {
		return nil, inbox.ErrPayload
	}
	c := inbox.Change{ExternalID: v.Issue.ID.String(), Key: fmt.Sprint(v.Issue.Number), Title: v.Issue.Title, Body: v.Issue.Body, State: v.Issue.State, UpdatedAt: v.Issue.UpdatedAt.UTC(), URL: source.Origin + "/" + v.Repository.FullName + "/issues/" + fmt.Sprint(v.Issue.Number)}
	if c.State != "open" && c.State != "closed" {
		return nil, inbox.ErrPayload
	}
	return &c, c.Validate()
}
