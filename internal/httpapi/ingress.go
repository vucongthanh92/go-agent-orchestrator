package httpapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
)

type IncomingStore interface {
	Receive(context.Context, string, string, string, *inbox.Change) error
}

// NewIngress exposes only signed webhook routes; never mount the private API here.
func NewIngress(store IncomingStore, sources []inbox.Source) (http.Handler, error) {
	if store == nil || len(sources) == 0 || len(sources) > 64 {
		return nil, inbox.ErrPayload
	}
	mux := http.NewServeMux()
	busy := make(chan struct{}, 8)
	seen := map[string]bool{}
	secretSeen := map[string]bool{}
	for _, source := range sources {
		secretDigest := inbox.Digest(source.Secret)
		if source.Validate() != nil || len(source.Secret) < 32 || len(source.Secret) > 4096 || seen[source.ID] || secretSeen[secretDigest] {
			return nil, inbox.ErrPayload
		}
		seen[source.ID] = true
		secretSeen[secretDigest] = true
		source.Secret = append([]byte(nil), source.Secret...)
		mux.HandleFunc("POST /webhooks/"+source.Provider+"/"+source.ID, func(w http.ResponseWriter, r *http.Request) {
			select {
			case busy <- struct{}{}:
				defer func() { <-busy }()
			default:
				writeJSON(w, 429, map[string]string{"error": "ingress busy"})
				return
			}
			media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || media != "application/json" || r.Header.Get("Content-Encoding") != "" {
				writeJSON(w, 415, map[string]string{"error": "JSON required"})
				return
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				writeJSON(w, 413, map[string]string{"error": "payload too large"})
				return
			}
			signatureHeader, deliveryHeader := "X-Hub-Signature-256", "X-GitHub-Delivery"
			if source.Provider == "jira" {
				signatureHeader, deliveryHeader = "X-Hub-Signature", "X-Atlassian-Webhook-Identifier"
			}
			if len(r.Header.Values(signatureHeader)) != 1 || !inbox.VerifySignature(raw, r.Header.Get(signatureHeader), source.Secret) {
				writeJSON(w, 401, map[string]string{"error": "invalid webhook signature"})
				return
			}
			id := r.Header.Get(deliveryHeader)
			if len(r.Header.Values(deliveryHeader)) != 1 || !inbox.ValidDelivery(id) {
				writeJSON(w, 400, map[string]string{"error": "one delivery ID required"})
				return
			}
			var change *inbox.Change
			event := r.Header.Get("X-GitHub-Event")
			if source.Provider == "github" {
				if len(r.Header.Values("X-GitHub-Event")) != 1 {
					writeJSON(w, 400, map[string]string{"error": "one event type required"})
					return
				}
				change, err = github.InboxIssue(raw, event, source)
			} else {
				event = "jira"
				change, err = jira.InboxIssue(raw, source)
			}
			if errors.Is(err, inbox.ErrUnsupported) {
				change = nil
				err = nil
			}
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": "invalid source payload"})
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			err = store.Receive(ctx, source.ID, id, inbox.Digest(append([]byte(event+"\x00"), raw...)), change)
			switch {
			case errors.Is(err, inbox.ErrConflict):
				writeJSON(w, 409, map[string]string{"error": "delivery conflict"})
			case errors.Is(err, inbox.ErrPayload):
				writeJSON(w, 400, map[string]string{"error": "invalid payload"})
			case err != nil:
				writeJSON(w, 503, map[string]string{"error": "webhook persistence unavailable"})
			default:
				writeJSON(w, 202, map[string]string{"status": "accepted"})
			}
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	return mux, nil
}
