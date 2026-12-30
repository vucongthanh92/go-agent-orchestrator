package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

func TestExecutionProfile(t *testing.T) {
	dsn := os.Getenv("EXECUTION_PROFILE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires empty migrated agent_orchestrator_test_execution_profile_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_execution_profile_") {
		t.Fatal("unexpected schema")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	vault, err := auth.NewVault(bytes.Repeat([]byte{94}, 32))
	must(err)
	store := postgres.GitHubOwner{DB: db, Vault: vault}
	setup, err := store.IssueSetup(ctx, "")
	must(err)
	start, err := store.Start(ctx, setup)
	must(err)
	flow, err := store.Consume(ctx, start.State, start.Browser)
	must(err)
	session, err := store.Finish(ctx, flow, gh.LoginGrant{Identity: gh.Identity{ID: 123, Login: "fixture-owner"}, Token: "offline-owner-token"})
	must(err)
	user := session.UserID
	newProject := func(name string, repository int64) string {
		t.Helper()
		org, err := store.CreateOrganization(ctx, user, name+"-org", name)
		must(err)
		project, err := store.CreateProject(ctx, user, name+"-project", org, name)
		must(err)
		if repository > 0 {
			_, err = store.LinkRepository(ctx, user, name+"-link", project, gh.PublicRepository{ID: repository, FullName: "fixture/" + name, HTMLURL: "https://github.com/fixture/" + name, DefaultBranch: "main"}, 0)
			must(err)
		}
		return project
	}
	alpha, beta, unlinked := newProject("alpha", 701), newProject("beta", 702), newProject("gamma", 0)

	const origin = "http://127.0.0.1:8080"
	handler, err := NewGitHubUI(db, GitHubUIConfig{Local: LocalUIConfig{Origin: origin}, Callback: origin + callbackPath, Vault: vault, Login: gh.OAuth{Transport: &offlineGitHub{}}})
	must(err)
	request := func(method, project, body, key, csrf string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+"/v1/ui/workspace/projects/"+project+"/execution-profile", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: ownerCookie, Value: session.Token})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	read := func(w *httptest.ResponseRecorder) postgres.ExecutionProfile {
		t.Helper()
		var profile postgres.ExecutionProfile
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &profile) != nil {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body)
		}
		return profile
	}
	rejected := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("HTTP %d want %d: %s", w.Code, want, w.Body)
		}
	}
	body := func(expected int64, settings execution.Settings) string {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"expected_revision": expected, "settings": settings})
		must(err)
		return string(raw)
	}
	tasks := postgres.Tasks{DB: db, TeamAccess: true}
	accept := func(project, key, fixture string) task.Receipt {
		t.Helper()
		receipt, err := tasks.Create(ctx, project, user, key, task.Intake{Title: "Fixture", Description: "Synthetic", BaseSHA: strings.Repeat("a", 40), FixtureID: fixture})
		must(err)
		return receipt
	}
	status := func(project string, receipt task.Receipt, execution, state string) task.RunStatus {
		t.Helper()
		run, err := tasks.RunStatus(ctx, project, user, receipt.RunID)
		must(err)
		if run.Execution != execution || run.State != state {
			t.Fatalf("run is %s/%s, want %s/%s", run.Execution, run.State, execution, state)
		}
		return run
	}

	// Nothing is active until the owner saves a profile.
	initial := read(request("GET", alpha, "", "", ""))
	if initial.Configured || initial.Revision != 1 || initial.Profile.RepositoryID != 701 || initial.Profile.TargetBranch != "main" {
		t.Fatal("unexpected default", initial)
	}
	before := accept(alpha, "before-profile", "")
	status(alpha, before, "handoff", "QUEUED")
	other := accept(beta, "other-project", "")

	settings := execution.Default()
	settings.AllowedPaths = []string{"internal"}
	rejected(request("GET", unlinked, "", "", ""), 403)
	rejected(request("POST", unlinked, body(1, settings), "unlinked", session.CSRF), 403)
	rejected(request("POST", alpha, body(1, settings), "no-csrf", ""), 403)
	rejected(request("POST", alpha, body(1, settings), "", session.CSRF), 400)
	rejected(request("POST", alpha, body(0, settings), "stale", session.CSRF), 409)
	rejected(request("POST", alpha, strings.Replace(body(1, settings), `"go_version"`, `"repository_id":702,"go_version"`, 1), "rebind", session.CSRF), 400)
	unsafe := settings
	unsafe.Checks = [][]string{{"go", "test", "-exec=/bin/sh", "./..."}}
	rejected(request("POST", alpha, body(1, unsafe), "unsafe", session.CSRF), 422)
	if read(request("GET", alpha, "", "", "")).Revision != 1 {
		t.Fatal("rejected input changed the policy")
	}

	// Saving binds new tasks and stops older ones for replanning.
	saved := read(request("POST", alpha, body(1, settings), "save", session.CSRF))
	if !saved.Configured || saved.Revision != 2 || saved.Profile.RepositoryID != 701 || saved.Profile.AllowedPaths[0] != "internal" {
		t.Fatal("profile not saved", saved)
	}
	if replay := read(request("POST", alpha, body(1, settings), "save", session.CSRF)); replay.Revision != 2 {
		t.Fatal("replay added a revision", replay.Revision)
	}
	stopped := status(alpha, before, "handoff", "NEEDS_HUMAN")
	if stopped.StopReason == nil || *stopped.StopReason != "POLICY_CHANGED" {
		t.Fatal("stop reason missing")
	}
	status(beta, other, "handoff", "QUEUED")
	if read(request("GET", beta, "", "", "")).Configured {
		t.Fatal("profile leaked to another project")
	}
	bound := accept(alpha, "with-profile", "")
	boundDigest := status(alpha, bound, "repository", "QUEUED").PolicyDigest
	status(alpha, accept(alpha, "fixture", "duplicate-credit-v1"), "fixture", "QUEUED")

	// Team settings keep the profile. Saving equal settings afterwards is a no-op.
	policy, err := (postgres.Team{DB: db}).SetPolicy(ctx, alpha, user, 2, json.RawMessage(`{"enabled_profiles":["fixture"]}`))
	must(err)
	if current := read(request("GET", alpha, "", "", "")); !current.Configured || current.Revision != 3 {
		t.Fatal("team settings dropped the profile", current)
	}
	queued := accept(alpha, "after-settings", "")
	if same := read(request("POST", alpha, body(3, settings), "same", session.CSRF)); same.Revision != 3 {
		t.Fatal("equal settings added a revision", same.Revision)
	}
	if run := status(alpha, queued, "repository", "QUEUED"); run.PolicyDigest != policy.Digest || run.PolicyDigest == boundDigest {
		t.Fatal("run is not bound to the current policy")
	}

	// A changed limit is a new approval boundary; the old run keeps its digest.
	settings.Limits.MaxRepairs = 0
	if changed := read(request("POST", alpha, body(3, settings), "limits", session.CSRF)); changed.Revision != 4 || changed.Profile.Limits.MaxRepairs != 0 {
		t.Fatal("limit change not saved", changed)
	}
	if run := status(alpha, queued, "repository", "NEEDS_HUMAN"); run.PolicyDigest != policy.Digest {
		t.Fatal("stopped run changed policy")
	}
	var config string
	must(db.Raw("SELECT config_json::text FROM policy_versions WHERE project_id=? AND revision=4", alpha).Row().Scan(&config))
	if !strings.Contains(config, "enabled_profiles") {
		t.Fatal("profile update dropped team settings")
	}

	// A candidate being published cannot lose its policy.
	publishing := accept(alpha, "publishing", "")
	must(db.Exec("UPDATE runs SET state='PUBLISHING' WHERE id=?", publishing.RunID).Error)
	settings.Limits.MaxRepairs = 2
	rejected(request("POST", alpha, body(4, settings), "during-publication", session.CSRF), 409)
	status(alpha, publishing, "repository", "PUBLISHING")

	// Role changes apply to reads, writes and replays.
	must(db.Exec("UPDATE project_members SET role='viewer' WHERE project_id=? AND user_id=?", alpha, user).Error)
	rejected(request("GET", alpha, "", "", ""), 403)
	rejected(request("POST", alpha, body(1, settings), "save", session.CSRF), 403)
}
