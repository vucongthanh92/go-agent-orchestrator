// Package jira supports the explicitly signed Jira Cloud admin webhook contract.
package jira

import (
	"encoding/json"
	"regexp"
	"slices"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

var issueKey = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[1-9][0-9]*$`)

func InboxIssue(raw []byte, source inbox.Source) (*inbox.Change, error) {
	var v struct {
		Event string `json:"webhookEvent"`
		Issue struct {
			ID     string `json:"id"`
			Key    string `json:"key"`
			Fields struct {
				Summary     string          `json:"summary"`
				Description json.RawMessage `json:"description"`
				Updated     string          `json:"updated"`
				Project     struct {
					ID string `json:"id"`
				} `json:"project"`
				Status struct {
					Name string `json:"name"`
				} `json:"status"`
			} `json:"fields"`
		} `json:"issue"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Issue.Fields.Project.ID != source.ContainerID || !issueKey.MatchString(v.Issue.Key) {
		return nil, inbox.ErrPayload
	}
	// Deletion needs tombstone/reconciliation semantics and is not accepted as an update.
	if !slices.Contains([]string{"jira:issue_created", "jira:issue_updated"}, v.Event) {
		return nil, inbox.ErrUnsupported
	}
	updated, err := time.Parse(time.RFC3339Nano, v.Issue.Fields.Updated)
	if err != nil {
		updated, err = time.Parse("2006-01-02T15:04:05.000-0700", v.Issue.Fields.Updated)
	}
	if err != nil {
		return nil, inbox.ErrPayload
	}
	body := ""
	if len(v.Issue.Fields.Description) != 0 && string(v.Issue.Fields.Description) != "null" {
		if json.Unmarshal(v.Issue.Fields.Description, &body) != nil {
			// Preserve ADF as inert JSON text; no HTML/rendered-content execution.
			var value any
			if json.Unmarshal(v.Issue.Fields.Description, &value) != nil {
				return nil, inbox.ErrPayload
			}
			encoded, _ := json.Marshal(value)
			body = string(encoded)
		}
	}
	c := inbox.Change{ExternalID: v.Issue.ID, Key: v.Issue.Key, Title: v.Issue.Fields.Summary, Body: body, State: v.Issue.Fields.Status.Name, UpdatedAt: updated.UTC(), URL: source.Origin + "/browse/" + v.Issue.Key}
	return &c, c.Validate()
}
