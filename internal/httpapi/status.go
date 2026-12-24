package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

func registerStatus(mux *http.ServeMux, store StatusStore, project, owner, token string) {
	for _, route := range []string{"GET /v1/tasks/{id}", "GET /v1/runs/{id}", "POST /v1/runs/{id}/cancel"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
			id := r.PathValue("id")
			if !uuidPattern.MatchString(id) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ID"})
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			var value any
			var err error
			code := http.StatusOK
			switch route {
			case "GET /v1/tasks/{id}":
				value, err = store.TaskStatus(ctx, project, owner, id)
			case "GET /v1/runs/{id}":
				value, err = store.RunStatus(ctx, project, owner, id)
			default:
				value, err = store.CancelRun(ctx, project, owner, id)
				code = http.StatusAccepted
			}
			switch {
			case err == nil:
				writeJSON(w, code, value)
			case errors.Is(err, gorm.ErrRecordNotFound):
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			case errors.Is(err, task.ErrKeyConflict):
				writeJSON(w, http.StatusConflict, map[string]string{"error": "run is terminal"})
			default:
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "request unavailable"})
			}
		})
	}
}
