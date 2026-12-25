package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

type PublicationRequester interface {
	RequestPublication(context.Context, string, string, string, task.Approval) (task.RunStatus, error)
}

func registerPublication(mux *http.ServeMux, store PublicationRequester, project, owner, token string) {
	mux.HandleFunc("POST /v1/runs/{id}/publish", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			writeJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		if !uuidPattern.MatchString(r.PathValue("id")) {
			writeJSON(w, 400, map[string]string{"error": "invalid ID"})
			return
		}
		var input task.Approval
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
			writeJSON(w, 400, map[string]string{"error": "invalid publication request"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		result, err := store.RequestPublication(ctx, project, owner, r.PathValue("id"), input)
		if err != nil {
			writeJSON(w, 409, map[string]string{"error": "publication request rejected"})
			return
		}
		writeJSON(w, 202, result)
	})
}
