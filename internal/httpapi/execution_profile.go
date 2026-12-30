package httpapi

import (
	"errors"
	"net/http"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func registerExecutionProfileRoutes(mux *http.ServeMux, store postgres.GitHubOwner,
	protected func(func(http.ResponseWriter, *http.Request, postgres.OwnerSession)) http.HandlerFunc,
	requestKey func(http.ResponseWriter, *http.Request) string, fail func(http.ResponseWriter, error)) {

	const path = "/v1/ui/workspace/projects/{project_id}/execution-profile"
	respond := func(w http.ResponseWriter, r *http.Request, project, user string) {
		result, err := store.ExecutionProfile(r.Context(), project, user)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, result)
	}
	mux.HandleFunc("GET "+path, protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project := r.PathValue("project_id")
		if !uuidPattern.MatchString(project) {
			writeJSON(w, 400, map[string]string{"error": "project ID required"})
			return
		}
		respond(w, r, project, s.UserID)
	}))
	mux.HandleFunc("POST "+path, protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project := r.PathValue("project_id")
		var input struct {
			Expected *int64             `json:"expected_revision"`
			Settings execution.Settings `json:"settings"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		if !uuidPattern.MatchString(project) || input.Expected == nil {
			writeJSON(w, 400, map[string]string{"error": "project and expected_revision required"})
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		err := store.SaveExecutionProfile(r.Context(), project, s.UserID, key, *input.Expected, input.Settings)
		switch {
		case err == nil:
			respond(w, r, project, s.UserID)
		case errors.Is(err, execution.ErrInvalidProfile):
			writeJSON(w, 422, map[string]string{"error": err.Error()})
		case errors.Is(err, inbox.ErrConflict):
			writeJSON(w, 409, map[string]string{"error": "project settings changed or publication is in progress; reload before saving"})
		default:
			fail(w, err)
		}
	}))
}
