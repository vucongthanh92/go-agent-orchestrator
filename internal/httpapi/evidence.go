package httpapi

import (
	"context"
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

type EvidenceStore interface {
	LiveOperations(context.Context, string, string, string) ([]task.RuntimeOperation, error)
	Events(context.Context, string, string, string, string) (task.AuditPage, error)
	Evidence(context.Context, string, string, string) (task.Evidence, error)
	Artifacts(context.Context, string, string, string) ([]task.Artifact, error)
	Proposal(context.Context, string, string, string) (workflow.Proposal, error)
}

func registerEvidence(mux *http.ServeMux, store EvidenceStore, project, owner, token string) {
	for _, kind := range []string{"events", "evidence", "artifacts", "proposal", "operations"} {
		mux.HandleFunc("GET /v1/runs/{id}/"+kind, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				writeJSON(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			if !uuidPattern.MatchString(r.PathValue("id")) {
				writeJSON(w, 400, map[string]string{"error": "invalid run ID"})
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			var result any
			var err error
			switch kind {
			case "operations":
				result, err = store.LiveOperations(ctx, project, owner, r.PathValue("id"))
			case "events":
				result, err = store.Events(ctx, project, owner, r.PathValue("id"), r.URL.Query().Get("cursor"))
			case "evidence":
				result, err = store.Evidence(ctx, project, owner, r.PathValue("id"))
			case "proposal":
				result, err = store.Proposal(ctx, project, owner, r.PathValue("id"))
			default:
				result, err = store.Artifacts(ctx, project, owner, r.PathValue("id"))
			}
			if err != nil {
				writeJSON(w, 404, map[string]string{"error": "evidence unavailable"})
				return
			}
			writeJSON(w, 200, result)
		})
	}
}
