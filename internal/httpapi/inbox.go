package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

type InboxStore interface {
	Inbox(context.Context, string, string, string) ([]inbox.Item, error)
	CreateInboxTask(context.Context, string, string, string, string, string, task.Intake) (task.Receipt, error)
}

func registerInbox(mux *http.ServeMux, store InboxStore, project, owner, token string) {
	for _, route := range []string{"GET /v1/projects/{project_id}/inbox", "POST /v1/projects/{project_id}/inbox/{item_id}/tasks"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				writeJSON(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			if !strings.EqualFold(project, r.PathValue("project_id")) {
				writeJSON(w, 404, map[string]string{"error": "not found"})
				return
			}
			if r.Method == http.MethodGet {
				before := r.URL.Query().Get("before")
				if before != "" && !uuidPattern.MatchString(before) {
					writeJSON(w, 400, map[string]string{"error": "invalid cursor"})
					return
				}
				items, err := store.Inbox(r.Context(), project, owner, before)
				if err != nil {
					writeJSON(w, 404, map[string]string{"error": "Inbox unavailable"})
					return
				}
				next := ""
				if len(items) == 50 {
					next = items[len(items)-1].ID
				}
				writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
				return
			}
			keys := r.Header.Values("Idempotency-Key")
			if !uuidPattern.MatchString(r.PathValue("item_id")) || len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || len(keys[0]) > 128 {
				writeJSON(w, 400, map[string]string{"error": "item ID and Idempotency-Key required"})
				return
			}
			var input struct {
				Revision string      `json:"accepted_revision"`
				Task     task.Intake `json:"task"`
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
			d.DisallowUnknownFields()
			if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || len(input.Revision) != 64 || !shaPattern.MatchString(input.Revision) || !shaPattern.MatchString(input.Task.BaseSHA) || !input.Task.ValidRuntime() || input.Task.Title != "" || input.Task.Description != "" {
				writeJSON(w, 400, map[string]string{"error": "accepted revision and task configuration required; content comes from source"})
				return
			}
			input.Task.BaseSHA = strings.ToLower(input.Task.BaseSHA)
			receipt, err := store.CreateInboxTask(r.Context(), project, owner, r.PathValue("item_id"), input.Revision, keys[0], input.Task)
			switch {
			case err == nil:
				writeJSON(w, 202, receipt)
			case errors.Is(err, inbox.ErrConflict), errors.Is(err, task.ErrKeyConflict):
				writeJSON(w, 409, map[string]string{"error": "source revision or task request changed"})
			case errors.Is(err, task.ErrAssignmentForbidden):
				writeJSON(w, 403, map[string]string{"error": "assignment forbidden"})
			default:
				writeJSON(w, 404, map[string]string{"error": "Inbox task unavailable"})
			}
		})
	}
}
