package github

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

var ErrWebhook = errors.New("unauthorized or unsupported GitHub webhook")

type IssueEvent struct {
	Action     string `json:"action"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`
	Issue struct {
		Number    int    `json:"number"`
		Title     string `json:"title"`
		Body      string `json:"body"`
		UpdatedAt string `json:"updated_at"`
	} `json:"issue"`
	Label struct {
		Name string `json:"name"`
	} `json:"label"`
}

// ValidateIssue checks the exact bytes before parsing them. The caller persists
// the delivery ID and event digest atomically with intake to deduplicate retries.
func ValidateIssue(body []byte, signature string, secret []byte, repository, actor string) (IssueEvent, error) {
	var event IssueEvent
	if len(secret) < 32 || len(body) > 1<<20 || !strings.HasPrefix(signature, "sha256=") {
		return event, ErrWebhook
	}
	actual, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return event, ErrWebhook
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(body)
	if !hmac.Equal(actual, mac.Sum(nil)) {
		return event, ErrWebhook
	}
	if json.Unmarshal(body, &event) != nil || event.Repository.FullName != repository ||
		event.Sender.Login != actor || event.Action != "labeled" || event.Label.Name != "agent-ready" ||
		event.Issue.Number < 1 || event.Issue.UpdatedAt == "" {
		return IssueEvent{}, ErrWebhook
	}
	return event, nil
}
