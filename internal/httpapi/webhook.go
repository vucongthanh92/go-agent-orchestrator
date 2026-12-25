package httpapi

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

type WebhookConfig struct {
	Project, Owner, Repository, Actor, BaseSHA string
	Secret                                     []byte
}

func NewWebhook(store postgres.Tasks, config WebhookConfig) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-GitHub-Event") != "issues" || !shaPattern.MatchString(config.BaseSHA) {
			writeJSON(w, 400, map[string]string{"error": "unsupported event"})
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			writeJSON(w, 413, map[string]string{"error": "payload too large"})
			return
		}
		event, err := github.ValidateIssue(body, r.Header.Get("X-Hub-Signature-256"), config.Secret, config.Repository, config.Actor)
		if err != nil {
			writeJSON(w, 401, map[string]string{"error": "unauthorized webhook"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		result, err := store.CreateWebhook(ctx, config.Project, config.Owner, r.Header.Get("X-GitHub-Delivery"), config.BaseSHA, body, event)
		if err != nil {
			writeJSON(w, 409, map[string]string{"error": "webhook intake rejected"})
			return
		}
		writeJSON(w, 202, result)
	})
}
