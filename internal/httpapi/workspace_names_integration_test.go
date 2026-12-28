package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func TestWorkspaceNameEditing(t *testing.T) {
	dsn := os.Getenv("WORKSPACE_NAMES_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_workspace_names_* schema")
	}
	db, closeDB, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_workspace_names_") {
		t.Fatal("unexpected schema")
	}
	ctx := t.Context()
	const user = "00000000-0000-0000-0000-000000000002"
	const org = "00000000-0000-0000-0000-000000000001"
	const project = "00000000-0000-0000-0000-000000000003"
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO organization_members(org_id,user_id,role) VALUES(?,?,'admin')", org, user)
	exec("INSERT INTO project_members VALUES(?,?,'project_lead')", project, user)
	exec("INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES(?,?,1000)", project, user)
	exec("INSERT INTO github_project_bindings(project_id,org_id,repository_id) VALUES(?,?,701)", project, org)
	exec("INSERT INTO approvals(id,run_id,actor_id,kind,decision,base_sha,plan_digest,policy_digest) VALUES(gen_random_uuid(),'00000000-0000-0000-0000-000000000006',?,'plan','approved','base','plan','fixture')", user)
	snapshot := func() string {
		t.Helper()
		parts := []string{}
		var raw string
		for _, table := range []string{"projects", "policy_versions", "tasks", "runs", "task_intake", "approvals", "quota_accounts", "github_project_bindings"} {
			expression := "to_jsonb(t)"
			if table == "projects" {
				expression = "to_jsonb(t)-'name'-'name_version'"
			}
			if err := db.Raw("SELECT COALESCE(jsonb_agg(x ORDER BY x::text),'[]'::jsonb)::text FROM (SELECT " + expression + " AS x FROM " + table + " t) s").Row().Scan(&raw); err != nil {
				t.Fatal(err)
			}
			parts = append(parts, raw)
		}
		return strings.Join(parts, "\n")
	}
	before := snapshot()
	vault, _ := auth.NewVault(bytes.Repeat([]byte{52}, 32))
	store := postgres.GitHubOwner{DB: db, Vault: vault}
	setup, err := store.IssueSetup(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	start, err := store.Start(ctx, setup)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := store.Consume(ctx, start.State, start.Browser)
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Finish(ctx, flow, gh.LoginGrant{Identity: gh.Identity{ID: 123, Login: "fixture-owner"}, Token: "synthetic-rename-token"})
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://127.0.0.1:8080"
	provider := &offlineGitHub{verifiers: map[string]bool{}}
	handler, err := NewGitHubUI(db, GitHubUIConfig{Local: LocalUIConfig{Origin: origin}, Callback: origin + callbackPath, Vault: vault, Login: gh.OAuth{Transport: provider}})
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: ownerCookie, Value: session.Token}
	request := func(method, path, body, key, csrf, requestOrigin string, sessionCookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if sessionCookie != nil {
			r.AddCookie(sessionCookie)
		}
		r.Header.Set("Content-Type", "application/json")
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	rename := func(kind, id, name string, version int, key string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"name": name, "expected_version": version})
		return request("PATCH", "/v1/ui/workspace/"+kind+"/"+id, string(raw), key, session.CSRF, origin, cookie)
	}
	code := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("HTTP %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	path := "/v1/ui/workspace/organizations/" + org
	valid := `{"name":"Renamed studio","expected_version":0}`
	code(request("PATCH", path, valid, "missing-auth", session.CSRF, origin, nil), 401)
	code(request("PATCH", path, valid, "pair-cookie", session.CSRF, origin, &http.Cookie{Name: uiCookie, Value: session.Token}), 401)
	code(request("PATCH", path, valid, "csrf", "wrong", origin, cookie), 403)
	code(request("PATCH", path, valid, "origin", session.CSRF, "https://evil.invalid", cookie), 403)
	code(request("PATCH", path, valid, "origin", session.CSRF, "", cookie), 403)
	code(request("PATCH", path, valid, "", session.CSRF, origin, cookie), 400)
	for _, body := range []string{`{"name":"New"}`, `{"name":"New","expected_version":-1}`, `{"name":"New","expected_version":0,"repo_external_id":"other"}`, `{"name":"New","expected_version":null}`, `{"name":"New","expected_version":0} {}`} {
		code(request("PATCH", path, body, "invalid", session.CSRF, origin, cookie), 400)
	}
	for _, name := range []string{"", "   ", " trailing ", "with\nnewline", "with\ttab", strings.Repeat("a", 121), strings.Repeat("界", 41)} {
		code(rename("organizations", org, name, 0, "invalid-name"), 400)
	}
	// Concurrent identical retries return exactly the same durable receipt and audit.
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- rename("organizations", org, "Renamed studio", 0, "rename-org") }()
	}
	wg.Wait()
	first, second := <-results, <-results
	code(first, 200)
	code(second, 200)
	if !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatal("replay receipt changed")
	}
	var receipt postgres.WorkspaceNameReceipt
	if err := json.Unmarshal(first.Body.Bytes(), &receipt); err != nil || receipt.ID != org || receipt.NameVersion != 1 || receipt.ChangedAt.IsZero() {
		t.Fatal("missing versioned audit receipt")
	}
	code(rename("organizations", org, "Different", 0, "rename-org"), 409)
	code(rename("organizations", org, "Stale", 0, "stale-org"), 409)
	// Competing project edits against one version have a single winner.
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- rename("projects", project, fmt.Sprintf("Project %d", i), 0, fmt.Sprintf("project-%d", i))
		}()
	}
	wg.Wait()
	first, second = <-results, <-results
	if !((first.Code == 200 && second.Code == 409) || (first.Code == 409 && second.Code == 200)) {
		t.Fatal("concurrent stale edits both succeeded or lost")
	}
	final := rename("projects", project, "Project final", 1, "project-final")
	code(final, 200)
	// Replay remains the original immutable result after later versions exist.
	code(rename("organizations", org, "Latest studio", 1, "latest-org"), 200)
	replay := rename("organizations", org, "Renamed studio", 0, "rename-org")
	code(replay, 200)
	if !bytes.Equal(replay.Body.Bytes(), firstReceiptJSON(receipt)) {
		t.Fatal("original replay was replaced by current name")
	}
	var audit struct {
		ActorID, BeforeName, AfterName string
		NameVersion                    int64
	}
	if err := db.Table("workspace_name_changes").Where("actor_id=? AND request_key=?", user, "rename-org").Take(&audit).Error; err != nil || audit.ActorID != user || audit.BeforeName != "test" || audit.AfterName != "Renamed studio" || audit.NameVersion != 1 {
		t.Fatal("audit mismatch")
	}
	var audits int64
	if err := db.Table("workspace_name_changes").Count(&audits).Error; err != nil || audits != 4 {
		t.Fatal("duplicate/missing audit")
	}
	// Current org/project authority is mandatory even for known request keys.
	exec("UPDATE organization_members SET role='member' WHERE org_id=? AND user_id=?", org, user)
	code(rename("organizations", org, "Renamed studio", 0, "rename-org"), 403)
	code(rename("projects", project, "Project final", 1, "project-final"), 403)
	exec("UPDATE organization_members SET role='admin' WHERE org_id=? AND user_id=?", org, user)
	exec("UPDATE project_members SET role='viewer' WHERE project_id=? AND user_id=?", project, user)
	code(rename("projects", project, "Project final", 1, "project-final"), 403)
	exec("UPDATE project_members SET role='project_lead' WHERE project_id=? AND user_id=?", project, user)
	exec("INSERT INTO membership_revocations(project_id,user_id) VALUES(?,?)", project, user)
	code(rename("projects", project, "Project final", 1, "project-final"), 403)
	exec("DELETE FROM membership_revocations WHERE project_id=? AND user_id=?", project, user)
	exec("INSERT INTO organizations(id,name) VALUES('00000000-0000-0000-0000-000000000080','Other organization')")
	exec("INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES('00000000-0000-0000-0000-000000000081','00000000-0000-0000-0000-000000000080','fixture','other','https://example.invalid/other','main')")
	code(rename("organizations", "00000000-0000-0000-0000-000000000080", "Forbidden", 0, "cross-org"), 403)
	code(rename("projects", "00000000-0000-0000-0000-000000000081", "Forbidden", 0, "cross-project"), 403)
	exec("DELETE FROM projects WHERE id='00000000-0000-0000-0000-000000000081'")
	exec("DELETE FROM organizations WHERE id='00000000-0000-0000-0000-000000000080'")
	// Simulate an audit write failure: the name/version update must roll back too.
	exec(`CREATE FUNCTION reject_name_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic audit failure'; END $$`)
	exec("CREATE TRIGGER reject_name_audit BEFORE INSERT ON workspace_name_changes FOR EACH ROW EXECUTE FUNCTION reject_name_audit()")
	code(rename("projects", project, "Must roll back", 2, "audit-failure"), 503)
	var saved struct {
		Name        string
		NameVersion int64
	}
	if err := db.Table("projects").Where("id=?", project).Take(&saved).Error; err != nil || saved.Name != "Project final" || saved.NameVersion != 2 {
		t.Fatal("failed audit left a partial rename")
	}
	exec("DROP TRIGGER reject_name_audit ON workspace_name_changes")
	exec("DROP FUNCTION reject_name_audit()")
	code(rename("projects", project, "After recovery", 2, "audit-failure"), 200)
	list := request("GET", "/v1/ui/onboarding", "", "", "", "", cookie)
	code(list, 200)
	var workspace postgres.Onboarding
	if err := json.Unmarshal(list.Body.Bytes(), &workspace); err != nil || len(workspace.Organizations) != 1 || workspace.Organizations[0].Name != "Latest studio" || workspace.Organizations[0].NameVersion != 2 || len(workspace.Projects) != 1 || workspace.Projects[0].Name != "After recovery" || workspace.Projects[0].NameVersion != 3 {
		t.Fatal("reload did not return persisted names/versions")
	}
	if after := snapshot(); before != after {
		t.Fatal("rename changed repository/configuration/history/evidence/budget")
	}
	if provider.exchanges != 0 {
		t.Fatal("rename invoked a provider")
	}
	exec("UPDATE owner_ui_sessions SET revoked_at=clock_timestamp()")
	code(rename("organizations", org, "After logout", 2, "revoked-session"), 401)
}
func firstReceiptJSON(receipt postgres.WorkspaceNameReceipt) []byte {
	data, _ := json.Marshal(receipt)
	return append(data, '\n')
}
