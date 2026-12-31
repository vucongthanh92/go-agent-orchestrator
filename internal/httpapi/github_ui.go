package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"gorm.io/gorm"
)

const ownerCookie = "gao_owner"
const flowCookie = "gao_github_flow"
const callbackPath = "/v1/ui/auth/github/callback"

type GitHubLogin interface {
	VerifyPublicIssues(context.Context, string, int64) error
	VerifyCommit(context.Context, string, int64, string, string) error
	Authorize(state, verifier string) string
	Exchange(context.Context, string, string) (gh.LoginGrant, error)
	Repositories(context.Context, string, int) (gh.RepositoryPage, error)
	Repository(context.Context, string, int64) (gh.PublicRepository, error)
}
type GitHubRepositoryReader interface {
	VerifyIssues(context.Context, int64, int64) error
	Repository(context.Context, int64, int64) (gh.PublicRepository, error)
	VerifyCommit(context.Context, int64, int64, string, string) error
}

type GitHubPublishGrantVerifier interface {
	Verify(context.Context, int64, int64) error
}

type GitHubUIConfig struct {
	SourceSync      bool
	JiraConnections JiraSourceVerifier
	PublishGrants   GitHubPublishGrantVerifier
	RepositoryRead  GitHubRepositoryReader
	Local           LocalUIConfig
	Callback        string
	Login           GitHubLogin
	Vault           *auth.Vault
}

func namedCookie(r *http.Request, name string) string {
	var found string
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == name {
			found = c.Value
			count++
		}
	}
	if count != 1 {
		return ""
	}
	return found
}
func hasCookie(r *http.Request, name string) bool {
	for _, c := range r.Cookies() {
		if c.Name == name {
			return true
		}
	}
	return false
}
func ownerSessionCookie(w http.ResponseWriter, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: ownerCookie, Value: token, Path: "/v1/ui", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: age})
}
func githubFlowCookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: value, Path: callbackPath, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func decodeUI(w http.ResponseWriter, r *http.Request, out any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		writeJSON(w, 400, map[string]string{"error": "invalid request"})
		return false
	}
	return true
}
func NewGitHubUI(db *gorm.DB, cfg GitHubUIConfig) (http.Handler, error) {
	callback, err := url.Parse(cfg.Callback)
	if err != nil || callback.Scheme != "http" || !loopbackHost(callback.Host) || callback.User != nil || callback.Path != callbackPath || callback.RawQuery != "" || callback.Fragment != "" || cfg.Login == nil || cfg.Vault == nil {
		return nil, errors.New("GitHub login requires a fixed HTTP loopback callback, OAuth client and credential vault")
	}
	if !localHTTP(cfg.Local.Origin) {
		return nil, errors.New("local UI origin required")
	}
	origin, _ := url.Parse(cfg.Local.Origin)
	// Use the same hostname as the browser: a Lax flow cookie must reach the callback.
	if origin.Hostname() != callback.Hostname() {
		return nil, errors.New("UI and callback must use the same loopback hostname")
	}
	store := postgres.GitHubOwner{DB: db, Vault: cfg.Vault}
	cfg.Local.Owner = &store
	local, err := NewLocalUI(db, cfg.Local)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/", local)
	busy := make(chan struct{}, 4)
	fail := func(w http.ResponseWriter, err error) {
		switch {
		case errors.Is(err, postgres.ErrForbidden):
			writeJSON(w, 403, map[string]string{"error": "access or setup rejected"})
		case errors.Is(err, inbox.ErrConflict):
			writeJSON(w, 409, map[string]string{"error": "request or repository already linked; refresh workspace"})
		case errors.Is(err, gh.ErrPublicRepository):
			writeJSON(w, 400, map[string]string{"error": "public repository required"})
		case errors.Is(err, gh.ErrLogin):
			writeJSON(w, 401, map[string]string{"error": "GitHub authorization expired or unavailable; sign in again"})
		default:
			writeJSON(w, 503, map[string]string{"error": "local workspace unavailable"})
		}
	}
	protected := func(next func(http.ResponseWriter, *http.Request, postgres.OwnerSession)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			s, err := store.Session(r.Context(), namedCookie(r, ownerCookie))
			if err != nil {
				if errors.Is(err, postgres.ErrForbidden) {
					ownerSessionCookie(w, "", -1)
					writeJSON(w, 401, map[string]string{"error": "GitHub owner session required"})
				} else {
					fail(w, err)
				}
				return
			}
			if r.Method != "GET" && (len(r.Header.Values("X-CSRF-Token")) != 1 || subtle.ConstantTimeCompare([]byte(s.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1) {
				writeJSON(w, 403, map[string]string{"error": "CSRF check failed"})
				return
			}
			next(w, r, s)
		}
	}
	mux.HandleFunc("GET /v1/ui/auth/github", func(w http.ResponseWriter, r *http.Request) {
		has, err := store.HasOwner(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		var s *postgres.OwnerSession
		if hasCookie(r, ownerCookie) {
			current, err := store.Session(r.Context(), namedCookie(r, ownerCookie))
			if err != nil {
				if !errors.Is(err, postgres.ErrForbidden) {
					fail(w, err)
					return
				}
				ownerSessionCookie(w, "", -1)
			} else {
				s = &current
			}
		}
		writeJSON(w, 200, map[string]any{"configured": true, "setup_required": !has, "session": s})
	})
	mux.HandleFunc("POST /v1/ui/auth/github/start", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Setup string `json:"setup_code"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		flow, err := store.Start(r.Context(), input.Setup)
		if err != nil {
			fail(w, err)
			return
		}
		githubFlowCookie(w, flow.Browser, 300)
		writeJSON(w, 200, map[string]string{"authorize_url": cfg.Login.Authorize(flow.State, flow.Verifier)})
	})
	mux.HandleFunc("GET "+callbackPath, func(w http.ResponseWriter, r *http.Request) {
		q, parseErr := url.ParseQuery(r.URL.RawQuery)
		if parseErr != nil || len(q["state"]) != 1 || len(q["code"]) > 1 || len(q["error"]) > 1 || len(q["code"]) == 1 && len(q["error"]) == 1 {
			http.Redirect(w, r, cfg.Local.Origin+"/login?result=invalid", http.StatusSeeOther)
			return
		}
		flow, err := store.Consume(r.Context(), q.Get("state"), namedCookie(r, flowCookie))
		if err != nil {
			http.Redirect(w, r, cfg.Local.Origin+"/login?result=invalid", http.StatusSeeOther)
			return
		}
		githubFlowCookie(w, "", -1)
		if q.Get("error") != "" || q.Get("code") == "" || len(q.Get("code")) > 1024 {
			http.Redirect(w, r, cfg.Local.Origin+"/login?result=denied", http.StatusSeeOther)
			return
		}
		grant, err := cfg.Login.Exchange(r.Context(), q.Get("code"), flow.Verifier)
		if err == nil {
			var session postgres.OwnerSession
			session, err = store.Finish(r.Context(), flow, grant)
			if err == nil {
				ownerSessionCookie(w, session.Token, 3600)
				sessionCookie(w, "", -1)
				http.Redirect(w, r, cfg.Local.Origin+"/onboarding", http.StatusSeeOther)
				return
			}
		}
		http.Redirect(w, r, cfg.Local.Origin+"/login?result=failed", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /v1/ui/onboarding", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		result, err := store.Workspace(r.Context(), s.UserID)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, struct {
			postgres.Onboarding
			PublishAppConfigured bool `json:"publish_app_configured"`
		}{Onboarding: result, PublishAppConfigured: cfg.PublishGrants != nil})
	}))
	requestKey := func(w http.ResponseWriter, r *http.Request) string {
		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || len(keys[0]) > 128 {
			writeJSON(w, 400, map[string]string{"error": "request key required"})
			return ""
		}
		return keys[0]
	}

	mux.HandleFunc("POST /v1/ui/workspace/projects/{project_id}/dispatch-budget", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project := r.PathValue("project_id")
		var input struct {
			Limit *int64 `json:"limit_units"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		if !uuidPattern.MatchString(project) || input.Limit == nil || *input.Limit < 0 {
			writeJSON(w, 400, map[string]string{"error": "project and nonnegative dispatch budget required"})
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		if err := store.SetDispatchBudget(r.Context(), project, s.UserID, key, *input.Limit); err != nil {
			if errors.Is(err, postgres.ErrQuota) {
				writeJSON(w, 409, map[string]string{"error": "budget cannot be below used and reserved units"})
			} else {
				fail(w, err)
			}
			return
		}
		writeJSON(w, 200, map[string]int64{"limit_units": *input.Limit})
	}))

	mux.HandleFunc("POST /v1/ui/workspace/projects/{project_id}/runs/{run_id}/recovery", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project, run := r.PathValue("project_id"), r.PathValue("run_id")
		if !uuidPattern.MatchString(project) || !uuidPattern.MatchString(run) {
			writeJSON(w, 400, map[string]string{"error": "project and run required"})
			return
		}
		var input postgres.RunRecoveryRequest
		if !decodeUI(w, r, &input) {
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		id, err := store.RecoverRun(r.Context(), project, s.UserID, run, key, input)
		switch {
		case errors.Is(err, postgres.ErrRecoveryInput):
			writeJSON(w, 400, map[string]string{"error": err.Error()})
		case errors.Is(err, postgres.ErrRecoveryBlocked):
			writeJSON(w, 409, map[string]string{"error": err.Error()})
		case postgres.IsNotFound(err):
			writeJSON(w, 404, map[string]string{"error": "run not found"})
		case err != nil:
			fail(w, err)
		default:
			writeJSON(w, 200, map[string]string{"run_id": id})
		}
	}))

	for _, resource := range []struct{ Path, Kind string }{{"organizations", "organization"}, {"projects", "project"}} {
		mux.HandleFunc("GET /v1/ui/workspace/"+resource.Path+"/{resource_id}/lifecycle", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
			if !uuidPattern.MatchString(r.PathValue("resource_id")) {
				writeJSON(w, 400, map[string]string{"error": "resource required"})
				return
			}
			view, err := store.Lifecycle(r.Context(), s.UserID, resource.Kind, r.PathValue("resource_id"))
			if err != nil {
				fail(w, err)
				return
			}
			writeJSON(w, 200, view)
		}))
		for _, action := range []string{"archive", "restore"} {
			mux.HandleFunc("POST /v1/ui/workspace/"+resource.Path+"/{resource_id}/"+action, protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
				var input struct {
					Expected     *int64 `json:"expected_version"`
					Confirmation string `json:"confirm_name"`
				}
				if !decodeUI(w, r, &input) {
					return
				}
				if input.Expected == nil || !uuidPattern.MatchString(r.PathValue("resource_id")) {
					writeJSON(w, 400, map[string]string{"error": "resource and expected_version required"})
					return
				}
				key := requestKey(w, r)
				if key == "" {
					return
				}
				receipt, err := store.ChangeLifecycle(r.Context(), s.UserID, key, resource.Kind, r.PathValue("resource_id"), action, input.Confirmation, *input.Expected)
				switch {
				case err == nil:
					writeJSON(w, 200, receipt)
				case errors.Is(err, postgres.ErrLifecycleInput):
					writeJSON(w, 400, map[string]string{"error": "valid confirmation and version required"})
				case errors.Is(err, postgres.ErrLifecycleConflict):
					writeJSON(w, 409, map[string]string{"error": "workspace changed or archive/restore blocked; refresh and inspect blockers"})
				default:
					fail(w, err)
				}
			}))
		}
	}
	mux.HandleFunc("GET /v1/ui/workspace/projects/{resource_id}/history", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		id, before := r.PathValue("resource_id"), r.URL.Query().Get("before")
		if !uuidPattern.MatchString(id) || (before != "" && !uuidPattern.MatchString(before)) {
			writeJSON(w, 400, map[string]string{"error": "project and cursor required"})
			return
		}
		history, err := store.History(r.Context(), s.UserID, id, before)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, history)
	}))
	for _, resource := range []struct{ Path, Kind string }{{"organizations", "organization"}, {"projects", "project"}} {
		mux.HandleFunc("PATCH /v1/ui/workspace/"+resource.Path+"/{resource_id}", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
			var input struct {
				Name     string `json:"name"`
				Expected *int64 `json:"expected_version"`
			}
			if !decodeUI(w, r, &input) {
				return
			}
			if input.Expected == nil || !uuidPattern.MatchString(r.PathValue("resource_id")) {
				writeJSON(w, 400, map[string]string{"error": "resource and expected_version required"})
				return
			}
			key := requestKey(w, r)
			if key == "" {
				return
			}
			receipt, err := store.RenameWorkspace(r.Context(), s.UserID, key, resource.Kind, r.PathValue("resource_id"), input.Name, *input.Expected)
			switch {
			case err == nil:
				writeJSON(w, 200, receipt)
			case errors.Is(err, postgres.ErrWorkspaceName):
				writeJSON(w, 400, map[string]string{"error": "name must contain 1-120 UTF-8 bytes without surrounding spaces or control characters"})
			case errors.Is(err, postgres.ErrNameConflict):
				writeJSON(w, 409, map[string]string{"error": "name or request changed; refresh Workspace before editing", "code": "name_conflict"})
			default:
				fail(w, err)
			}
		}))
	}
	mux.HandleFunc("POST /v1/ui/workspace/projects/{project_id}/tasks", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project := r.PathValue("project_id")
		if !uuidPattern.MatchString(project) {
			writeJSON(w, 404, map[string]string{"error": "project not found"})
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		var input struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			BaseSHA     string `json:"base_sha"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		input.Title = strings.TrimSpace(input.Title)
		input.Description = strings.TrimSpace(input.Description)
		if input.Title == "" || len(input.Title) > 256 || input.Description == "" || len(input.BaseSHA) != 40 || !shaPattern.MatchString(input.BaseSHA) {
			writeJSON(w, 400, map[string]string{"error": "expected title, description and an immutable base_sha"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		binding, err := store.ManualTaskRepository(ctx, project, s.UserID)
		if err != nil {
			if errors.Is(err, postgres.ErrForbidden) {
				writeJSON(w, 404, map[string]string{"error": "project unavailable"})
			} else {
				writeJSON(w, 503, map[string]string{"error": "repository binding unavailable"})
			}
			return
		}
		sha := strings.ToLower(input.BaseSHA)
		if binding.ReadInstallationID > 0 {
			if cfg.RepositoryRead == nil {
				err = gh.ErrRepositoryRead
			} else {
				err = cfg.RepositoryRead.VerifyCommit(ctx, binding.ReadInstallationID, binding.RepositoryID, binding.TargetBranch, sha)
			}
		} else {
			token, credentialErr := store.Credential(ctx, s.UserID)
			if credentialErr != nil {
				fail(w, credentialErr)
				return
			}
			err = cfg.Login.VerifyCommit(ctx, token, binding.RepositoryID, binding.TargetBranch, sha)
		}
		if err != nil {
			if errors.Is(err, gh.ErrCommitUnverified) {
				writeJSON(w, 422, map[string]string{"error": "commit is not reachable from the linked target branch"})
			} else {
				writeJSON(w, 503, map[string]string{"error": "repository verification unavailable"})
			}
			return
		}
		receipt, err := store.CreateVerifiedManualTask(ctx, project, s.UserID, "owner-ui/manual/"+key, binding, task.Intake{
			Title: input.Title, Description: input.Description, BaseSHA: sha,
		})
		switch {
		case err == nil:
			writeJSON(w, 202, receipt)
		case errors.Is(err, postgres.ErrForbidden), errors.Is(err, task.ErrProjectUnavailable), errors.Is(err, gorm.ErrRecordNotFound):
			writeJSON(w, 404, map[string]string{"error": "project unavailable"})
		case errors.Is(err, task.ErrKeyConflict):
			writeJSON(w, 409, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, 503, map[string]string{"error": "task intake unavailable"})
		}
	}))
	mux.HandleFunc("POST /v1/ui/onboarding/organizations", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		var input struct {
			Name string `json:"name"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		id, err := store.CreateOrganization(r.Context(), s.UserID, key, input.Name)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": id})
	}))
	mux.HandleFunc("POST /v1/ui/onboarding/projects", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		var input struct {
			Name string `json:"name"`
			Org  string `json:"org_id"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		if !uuidPattern.MatchString(input.Org) {
			writeJSON(w, 400, map[string]string{"error": "organization required"})
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		id, err := store.CreateProject(r.Context(), s.UserID, key, input.Org, input.Name)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": id})
	}))
	mux.HandleFunc("GET /v1/ui/onboarding/repositories", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		page := 1
		if r.URL.Query().Has("page") {
			page, _ = strconv.Atoi(r.URL.Query().Get("page"))
		}
		if page < 1 || page > 1000 {
			writeJSON(w, 400, map[string]string{"error": "invalid page"})
			return
		}
		token, err := store.Credential(r.Context(), s.UserID)
		if err != nil {
			fail(w, err)
			return
		}
		rows, err := cfg.Login.Repositories(r.Context(), token, page)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"repositories": rows.Repositories, "page": page, "has_more": rows.HasMore})
	}))
	mux.HandleFunc("POST /v1/ui/onboarding/repository", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		var input struct {
			Project      string `json:"project_id"`
			Repository   int64  `json:"repository_id"`
			Installation int64  `json:"read_installation_id"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		if !uuidPattern.MatchString(input.Project) || input.Repository <= 0 || input.Installation < 0 {
			writeJSON(w, 400, map[string]string{"error": "project and repository required"})
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := store.AuthorizeRepositoryLink(ctx, input.Project, s.UserID); err != nil {
			fail(w, err)
			return
		}
		var repo gh.PublicRepository
		var err error
		if input.Installation > 0 {
			if cfg.RepositoryRead != nil {
				repo, err = cfg.RepositoryRead.Repository(ctx, input.Installation, input.Repository)
			} else {
				err = gh.ErrRepositoryRead
			}
			if err != nil {
				writeJSON(w, 503, map[string]string{"error": "GitHub repository read grant unavailable"})
				return
			}
		} else {
			token, err := store.Credential(ctx, s.UserID)
			if err != nil {
				fail(w, err)
				return
			}
			repo, err = cfg.Login.Repository(ctx, token, input.Repository)
			if err != nil {
				fail(w, err)
				return
			}
		}
		id, err := store.LinkRepository(ctx, s.UserID, key, input.Project, repo, input.Installation)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"id": id})
	}))
	registerTaskSourceRoutes(mux, cfg, store, protected, requestKey, fail)
	registerExecutionProfileRoutes(mux, store, protected, requestKey, fail)
	mux.HandleFunc("POST /v1/ui/workspace/projects/{project_id}/publish-grant", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		project := r.PathValue("project_id")
		var input struct {
			Installation int64 `json:"installation_id"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		if !uuidPattern.MatchString(project) || input.Installation <= 0 {
			writeJSON(w, 400, map[string]string{"error": "project and publish installation required"})
			return
		}
		key := requestKey(w, r)
		if key == "" {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		binding, err := store.ManualTaskRepository(ctx, project, s.UserID)
		if err != nil {
			fail(w, err)
			return
		}
		if input.Installation == binding.ReadInstallationID {
			writeJSON(w, 400, map[string]string{"error": "publish installation must be separate from the read installation"})
			return
		}
		if cfg.PublishGrants == nil || cfg.PublishGrants.Verify(ctx, input.Installation, binding.RepositoryID) != nil {
			writeJSON(w, 503, map[string]string{"error": "GitHub publish grant unavailable"})
			return
		}
		if err := store.SavePublishGrant(ctx, project, s.UserID, key, binding, input.Installation); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "verified"})
	}))
	mux.HandleFunc("POST /v1/ui/onboarding/active-project", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		var input struct {
			Project string `json:"project_id"`
		}
		if !decodeUI(w, r, &input) {
			return
		}
		if !uuidPattern.MatchString(input.Project) {
			writeJSON(w, 400, map[string]string{"error": "project required"})
			return
		}
		if err := store.Activate(r.Context(), namedCookie(r, ownerCookie), input.Project); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "active"})
	}))
	mux.HandleFunc("POST /v1/ui/auth/logout", protected(func(w http.ResponseWriter, r *http.Request, s postgres.OwnerSession) {
		if err := store.Logout(r.Context(), namedCookie(r, ownerCookie)); err != nil {
			fail(w, err)
			return
		}
		ownerSessionCookie(w, "", -1)
		writeJSON(w, 200, map[string]string{"status": "disconnected"})
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		isCallback := r.URL.Path == callbackPath && r.Method == "GET"
		originHeader := r.Header.Get("Origin")
		if r.Host != callback.Host && r.Host != origin.Host || len(r.Header.Values("Origin")) > 1 || (!isCallback && ((originHeader != "" && originHeader != cfg.Local.Origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Method != "GET" && originHeader != cfg.Local.Origin))) || (isCallback && r.Host != callback.Host) {
			writeJSON(w, 403, map[string]string{"error": "local origin required"})
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			writeJSON(w, 429, map[string]string{"error": "local UI busy"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}
