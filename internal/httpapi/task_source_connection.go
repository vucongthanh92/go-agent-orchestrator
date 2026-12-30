package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

type JiraSourceVerifier interface {
	VerifyProject(context.Context, string, int64) error
}

func registerTaskSourceRoutes(mux *http.ServeMux, cfg GitHubUIConfig, store postgres.GitHubOwner,
	protected func(func(http.ResponseWriter, *http.Request, postgres.OwnerSession)) http.HandlerFunc,
	requestKey func(http.ResponseWriter, *http.Request) string, fail func(http.ResponseWriter, error)) {

	const path = "/v1/ui/workspace/projects/{project_id}/task-sources"
	mux.HandleFunc("GET "+path, protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project := r.PathValue("project_id")
		if !uuidPattern.MatchString(project) {
			writeJSON(w, 400, map[string]string{"error": "project ID required"})
			return
		}
		connections, err := store.TaskSourceConnections(r.Context(), project, s.UserID)
		if err != nil {
			fail(w, err)
			return
		}
		var syncStatuses []postgres.TaskSourceSyncStatus
		if cfg.SourceSync {
			syncStatuses, err = store.TaskSourceSyncStatuses(r.Context(), project, s.UserID)
			if err != nil {
				fail(w, err)
				return
			}
		}
		writeJSON(w, 200, map[string]any{"connections": connections, "jira_configured": cfg.JiraConnections != nil, "sync_enabled": cfg.SourceSync, "sync": syncStatuses})
	}))
	mutation := func(check bool) http.HandlerFunc {
		return protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
			project := r.PathValue("project_id")
			provider := r.PathValue("provider")
			if !uuidPattern.MatchString(project) || (provider != "github" && provider != "jira") {
				writeJSON(w, 400, map[string]string{"error": "project and supported source provider required"})
				return
			}
			binding, err := store.ManualTaskRepository(r.Context(), project, s.UserID)
			if err != nil {
				fail(w, err)
				return
			}
			if check {
				connection, err := store.TaskSourceConnection(r.Context(), project, provider)
				if errors.Is(err, postgres.ErrOnboarding) {
					writeJSON(w, 404, map[string]string{"error": "source not configured"})
					return
				}
				if err != nil {
					fail(w, err)
					return
				}
				available := verifyTaskSource(r.Context(), cfg, store, s.UserID, binding, connection) == nil
				if err := store.RecordTaskSourceCheck(r.Context(), project, s.UserID, binding, connection, available); err != nil {
					fail(w, err)
					return
				}
				writeJSON(w, 200, map[string]bool{"available": available})
				return
			}
			var input struct {
				CloudID   string `json:"cloud_id"`
				ProjectID int64  `json:"jira_project_id"`
			}
			if !decodeUI(w, r, &input) {
				return
			}
			key := requestKey(w, r)
			if key == "" {
				return
			}
			connection := postgres.TaskSourceConnection{Provider: provider, ExternalID: binding.RepositoryID}
			if provider == "jira" {
				if !jira.ValidCloudID(input.CloudID) || input.ProjectID <= 0 {
					writeJSON(w, 400, map[string]string{"error": "Jira Cloud ID and numeric project ID required"})
					return
				}
				connection.CloudID, connection.ExternalID = strings.ToLower(input.CloudID), input.ProjectID
			} else if input.CloudID != "" || input.ProjectID != 0 {
				writeJSON(w, 400, map[string]string{"error": "GitHub Issues uses the linked repository"})
				return
			}
			if err := verifyTaskSource(r.Context(), cfg, store, s.UserID, binding, connection); err != nil {
				writeJSON(w, 503, map[string]string{"error": "source connection could not be verified"})
				return
			}
			if err := store.SaveTaskSourceConnection(r.Context(), project, s.UserID, key, binding, connection); err != nil {
				fail(w, err)
				return
			}
			writeJSON(w, 200, map[string]bool{"available": true})
		})
	}
	mux.HandleFunc("POST "+path+"/{provider}", mutation(false))
	mux.HandleFunc("POST "+path+"/{provider}/check", mutation(true))
	if cfg.SourceSync {
		mux.HandleFunc("POST "+path+"/{provider}/sync", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
			project, provider := r.PathValue("project_id"), r.PathValue("provider")
			var input struct {
				Run      bool  `json:"run"`
				Periodic *bool `json:"periodic"`
			}
			if !decodeUI(w, r, &input) {
				return
			}
			if !uuidPattern.MatchString(project) || (provider != "github" && provider != "jira") || (!input.Run && input.Periodic == nil) {
				writeJSON(w, 400, map[string]string{"error": "project, source provider and sync action required"})
				return
			}
			if err := store.ControlTaskSourceSync(r.Context(), project, s.UserID, provider, input.Run, input.Periodic); err != nil {
				if errors.Is(err, postgres.ErrOnboarding) {
					writeJSON(w, 404, map[string]string{"error": "source not configured"})
					return
				}
				fail(w, err)
				return
			}
			writeJSON(w, 202, map[string]string{"status": "accepted"})
		}))
	}

}

func verifyTaskSource(ctx context.Context, cfg GitHubUIConfig, store postgres.GitHubOwner, user string, binding postgres.ManualTaskRepository, connection postgres.TaskSourceConnection) error {
	if connection.Provider == "jira" {
		if cfg.JiraConnections == nil {
			return jira.ErrConnection
		}
		return cfg.JiraConnections.VerifyProject(ctx, connection.CloudID, connection.ExternalID)
	}
	if connection.ExternalID != binding.RepositoryID {
		return gh.ErrIssuesUnavailable
	}
	if binding.ReadInstallationID > 0 {
		if cfg.RepositoryRead == nil {
			return gh.ErrIssuesUnavailable
		}
		return cfg.RepositoryRead.VerifyIssues(ctx, binding.ReadInstallationID, binding.RepositoryID)
	}
	token, err := store.Credential(ctx, user)
	if err != nil {
		return err
	}
	return cfg.Login.VerifyPublicIssues(ctx, token, binding.RepositoryID)
}
