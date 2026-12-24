package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

type ApprovalStore interface {
	Approve(context.Context, string, string, string, task.Approval) (task.RunStatus, error)
}

func registerApprovals(mux *http.ServeMux, store ApprovalStore, project, owner, token string) {
	mux.HandleFunc("POST /v1/runs/{id}/approvals", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			writeJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		if !uuidPattern.MatchString(r.PathValue("id")) {
			writeJSON(w, 400, map[string]string{"error": "invalid ID"})
			return
		}
		var input task.Approval
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
			writeJSON(w, 400, map[string]string{"error": "invalid approval"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		result, err := store.Approve(ctx, project, owner, r.PathValue("id"), input)
		switch {
		case err == nil:
			writeJSON(w, 200, result)
		case errors.Is(err, task.ErrKeyConflict):
			writeJSON(w, 409, map[string]string{"error": "stale or invalid approval"})
		default:
			writeJSON(w, 404, map[string]string{"error": "approval unavailable"})
		}
	})
}
