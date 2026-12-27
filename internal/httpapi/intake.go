package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	shaPattern  = regexp.MustCompile(`^([0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)
)

type IntakeStore interface {
	Create(context.Context, string, string, string, task.Intake) (task.Receipt, error)
}

type StatusStore interface {
	TaskStatus(context.Context, string, string, string) (task.Status, error)
	RunStatus(context.Context, string, string, string) (task.RunStatus, error)
	CancelRun(context.Context, string, string, string) (task.RunStatus, error)
}

// NewIntake binds a single local development identity and project. Bind the
// server to loopback until a production authentication adapter is available.
func NewIntake(store IntakeStore, project, owner, token string) (http.Handler, error) {
	if store == nil || !uuidPattern.MatchString(project) || !uuidPattern.MatchString(owner) || len(token) < 32 {
		return nil, errors.New("task intake requires a store, project and owner UUIDs, and a token of at least 32 bytes")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/{project_id}/tasks", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if !strings.EqualFold(project, r.PathValue("project_id")) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
			return
		}
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || len(keys[0]) > 128 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "one Idempotency-Key of at most 128 bytes is required"})
			return
		}
		var input task.Intake
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF ||
			!input.ValidRuntime() || strings.TrimSpace(input.Title) == "" || len(input.Title) > 256 ||
			strings.TrimSpace(input.Description) == "" || !shaPattern.MatchString(input.BaseSHA) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected title, description and an immutable base_sha"})
			return
		}
		input.BaseSHA = strings.ToLower(input.BaseSHA)
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		receipt, err := store.Create(ctx, project, owner, keys[0], input)
		switch {
		case err == nil:
			writeJSON(w, http.StatusAccepted, receipt)
		case errors.Is(err, task.ErrAssignmentForbidden):
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "project lead required for role assignments"})
		case errors.Is(err, task.ErrKeyConflict):
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		case errors.Is(err, task.ErrProjectUnavailable):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "task intake unavailable"})
		}
	})
	if status, ok := store.(StatusStore); ok {
		registerStatus(mux, status, project, owner, token)
	}
	if approvals, ok := store.(ApprovalStore); ok {
		registerApprovals(mux, approvals, project, owner, token)
	}
	if evidence, ok := store.(EvidenceStore); ok {
		registerEvidence(mux, evidence, project, owner, token)
	}
	if publisher, ok := store.(PublicationRequester); ok {
		registerPublication(mux, publisher, project, owner, token)
	}
	if incoming, ok := store.(InboxStore); ok {
		registerInbox(mux, incoming, project, owner, token)
	}
	return mux, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
