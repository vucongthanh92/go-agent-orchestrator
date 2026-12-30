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
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/sourcesync"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

// l2Provider serves connection checks and sync pages for the same upstream targets.
type l2Provider struct {
	connections *offlineGitHub
	sync        *syncTransport
}

func (p l2Provider) RoundTrip(r *http.Request) (*http.Response, error) {
	query := r.URL.Query()
	sweep := query.Get("sort") == "created" || strings.Contains(r.URL.Path, "/issues/") ||
		strings.HasSuffix(r.URL.Path, "/serverInfo") || strings.Contains(query.Get("jql"), "ORDER BY")
	if sweep {
		return p.sync.RoundTrip(r)
	}
	return p.connections.RoundTrip(r)
}

func TestL2WorkspaceAcceptance(t *testing.T) {
	dsn := os.Getenv("L2_ACCEPTANCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires empty migrated agent_orchestrator_test_l2_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_l2_") {
		t.Fatal("unexpected schema")
	}

	provider := l2Provider{connections: &offlineGitHub{verifiers: map[string]bool{}}, sync: &syncTransport{}}
	vault, err := auth.NewVault(bytes.Repeat([]byte{90}, 32))
	if err != nil {
		t.Fatal(err)
	}
	jiraConnections, err := jira.NewConnections(strings.NewReader(`[{"cloud_id":"`+fixtureCloudID+`","email":"fixture@example.test","token":"offline-jira-token"}]`), provider)
	if err != nil {
		t.Fatal(err)
	}
	store := postgres.GitHubOwner{DB: db, Vault: vault}
	setup, err := store.IssueSetup(ctx, "")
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
	session, err := store.Finish(ctx, flow, gh.LoginGrant{Identity: gh.Identity{ID: 123, Login: "fixture-owner"}, Token: "offline-owner-token"})
	if err != nil {
		t.Fatal(err)
	}

	const origin = "http://127.0.0.1:8080"
	// open builds the API and sync service on a fresh pool, as a restarted process would.
	open := func() (http.Handler, sourcesync.Service) {
		t.Helper()
		pool, closePool, err := postgres.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = closePool() })
		login := gh.OAuth{Transport: provider}
		handler, err := NewGitHubUI(pool, GitHubUIConfig{Local: LocalUIConfig{Origin: origin}, Callback: origin + callbackPath, Vault: vault, Login: login, JiraConnections: jiraConnections, SourceSync: true})
		if err != nil {
			t.Fatal(err)
		}
		return handler, sourcesync.Service{Store: postgres.GitHubOwner{DB: pool, Vault: vault}, GitHub: login, Jira: jiraConnections}
	}
	handler, service := open()
	request := func(method, path, body, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+"/v1/ui/"+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: ownerCookie, Value: session.Token})
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("X-CSRF-Token", session.CSRF)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, want int, out any) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("HTTP %d want %d: %s", w.Code, want, w.Body)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	count := func(want int64, query string, args ...any) {
		t.Helper()
		var got int64
		if err := db.Raw(query, args...).Row().Scan(&got); err != nil || got != want {
			t.Fatalf("got %d want %d (%v): %s", got, want, err, query)
		}
	}
	const itemsByProject = "SELECT count(*) FROM inbox_items i JOIN incoming_sources s ON s.id=i.source_id WHERE s.project_id=?"
	const tasksByProject = "SELECT count(*) FROM tasks WHERE project_id=?"

	// Both projects use the same upstream repository and Jira project on purpose:
	// identical external IDs must still resolve to separate project records.
	newProject := func(name string) string {
		t.Helper()
		var org, project struct {
			ID string `json:"id"`
		}
		expect(request("POST", "onboarding/organizations", fmt.Sprintf(`{"name":"%s org"}`, name), name+"-org"), 200, &org)
		expect(request("POST", "onboarding/projects", fmt.Sprintf(`{"org_id":%q,"name":"%s project"}`, org.ID, name), name+"-project"), 200, &project)
		expect(request("POST", "onboarding/repository", fmt.Sprintf(`{"project_id":%q,"repository_id":701}`, project.ID), name+"-link"), 200, nil)
		sources := "workspace/projects/" + project.ID + "/task-sources/"
		expect(request("POST", sources+"github", "{}", name+"-github"), 200, nil)
		expect(request("POST", sources+"jira", fmt.Sprintf(`{"cloud_id":%q,"jira_project_id":10001}`, fixtureCloudID), name+"-jira"), 200, nil)
		return project.ID
	}
	alpha, beta := newProject("Alpha"), newProject("Beta")
	count(2, "SELECT count(DISTINCT org_id) FROM projects WHERE id IN (?,?)", alpha, beta)

	sweep := func(project string) {
		t.Helper()
		for _, source := range []string{"github", "jira"} {
			expect(request("POST", "workspace/projects/"+project+"/task-sources/"+source+"/sync", `{"run":true}`, ""), 202, nil)
		}
		// Each step handles one batch; ten steps cover both sources and idle polls.
		for range 10 {
			if err := service.Step(ctx); err != nil {
				t.Fatal(err)
			}
		}
		count(2, "SELECT count(*) FROM task_source_sync WHERE project_id=? AND last_result='complete' AND NOT requested", project)
	}
	inboxOf := func(project string) map[string]inbox.Item {
		t.Helper()
		expect(request("POST", "onboarding/active-project", fmt.Sprintf(`{"project_id":%q}`, project), ""), 200, nil)
		var page struct {
			Items []inbox.Item `json:"items"`
		}
		expect(request("GET", "inbox?project_id="+beta, "", ""), 200, &page)
		items := map[string]inbox.Item{}
		for _, item := range page.Items {
			count(1, "SELECT count(*) FROM incoming_sources WHERE id=? AND project_id=?", item.SourceID, project)
			items[item.ExternalID] = item
		}
		if len(items) != len(page.Items) {
			t.Fatal("duplicate external item in one project")
		}
		return items
	}

	// A signed webhook source exists before sync; both must share one identity.
	webhook := incomingSource("github")
	webhook.ProjectID, webhook.OwnerID, webhook.ContainerID = alpha, session.UserID, "701"
	incoming := postgres.Incoming{DB: db}
	if err := incoming.RegisterSource(ctx, webhook); err != nil {
		t.Fatal(err)
	}
	ingress, err := NewIngress(incoming, []inbox.Source{webhook})
	if err != nil {
		t.Fatal(err)
	}
	deliver := func(id, title, updated string) {
		t.Helper()
		raw := bytes.ReplaceAll(githubIncoming(title, updated), []byte(`"id":123,"full_name":"fixture/repo"`), []byte(`"id":701,"full_name":"fixture/public"`))
		r := httptest.NewRequest("POST", "/webhooks/github/"+webhook.ID, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-GitHub-Event", "issues")
		r.Header.Set("X-GitHub-Delivery", id)
		r.Header.Set("X-Hub-Signature-256", signIncoming(raw, webhook.Secret))
		w := httptest.NewRecorder()
		ingress.ServeHTTP(w, r)
		expect(w, 202, nil)
	}

	sweep(alpha)
	count(6, itemsByProject, alpha)
	count(0, itemsByProject, beta)
	count(0, "SELECT count(*) FROM task_source_sync WHERE project_id=?", beta)
	sweep(beta)
	count(6, itemsByProject, alpha)
	count(6, itemsByProject, beta)
	count(0, "SELECT count(*) FROM tasks")
	count(0, "SELECT count(*) FROM runs")

	betaItems := inboxOf(beta)
	alphaItems := inboxOf(alpha)
	if len(alphaItems) != 6 || len(betaItems) != 6 {
		t.Fatal("incomplete Inbox", len(alphaItems), len(betaItems))
	}
	for id, item := range alphaItems {
		if other, ok := betaItems[id]; !ok || other.ID == item.ID || other.SourceID == item.SourceID {
			t.Fatal("projects share an Inbox record", id)
		}
	}

	// GitHub issue 456 is accepted in Alpha while Alpha is the active project.
	const issue = "456"
	convert := func(item inbox.Item, key string) *httptest.ResponseRecorder {
		return request("POST", "inbox/"+item.ID+"/tasks", fmt.Sprintf(`{"accepted_revision":%q,"base_sha":%q}`, item.Revision, strings.Repeat("b", 40)), key)
	}
	expect(convert(betaItems[issue], "cross-project"), 404, nil)
	count(0, "SELECT count(*) FROM tasks")

	const clients = 4 // the local UI admits at most four requests at once
	responses := make([]*httptest.ResponseRecorder, clients)
	var wg sync.WaitGroup
	for i := range clients {
		wg.Go(func() { responses[i] = convert(alphaItems[issue], fmt.Sprintf("accept-%d", i)) })
	}
	wg.Wait()
	var accepted task.Receipt
	winner := ""
	for i, w := range responses {
		if w.Code == http.StatusConflict {
			continue
		}
		if winner != "" {
			t.Fatal("one revision accepted more than once")
		}
		expect(w, 202, &accepted)
		winner = fmt.Sprintf("accept-%d", i)
	}
	if winner == "" {
		t.Fatal("revision was not accepted")
	}
	count(1, tasksByProject, alpha)
	count(0, tasksByProject, beta)

	// Restart, replay, repeated sync and an overlapping delivery add nothing.
	handler, service = open()
	var replay task.Receipt
	expect(convert(alphaItems[issue], winner), 202, &replay)
	if replay != accepted {
		t.Fatal("replay after restart changed the receipt", replay, accepted)
	}
	deliver("l2-overlap", "Owner signed request", "2026-12-28T12:00:00Z")
	sweep(alpha)
	count(6, itemsByProject, alpha)
	count(6, "SELECT count(*) FROM inbox_revisions r JOIN inbox_items i ON i.id=r.item_id JOIN incoming_sources s ON s.id=i.source_id WHERE s.project_id=?", alpha)
	count(1, "SELECT count(*) FROM tasks")

	// A newer source revision stays visible but cannot create a second task.
	deliver("l2-edit", "Later external edit", "2026-12-28T13:00:00Z")
	edited := inboxOf(alpha)[issue]
	if edited.Revision == alphaItems[issue].Revision || edited.AcceptedRevision != alphaItems[issue].Revision || edited.TaskID != accepted.TaskID {
		t.Fatal("edit lost the accepted revision", edited)
	}
	expect(convert(edited, "accept-edit"), 409, nil)
	count(1, tasksByProject, alpha)
	var payload string
	if err := db.Raw("SELECT request_payload::text FROM task_intake WHERE task_id=?", accepted.TaskID).Row().Scan(&payload); err != nil || !strings.Contains(payload, "Owner signed request") || strings.Contains(payload, "Later external edit") {
		t.Fatal("accepted snapshot changed", err)
	}

	// Beta keeps its own head and task link for the same upstream issue.
	untouched := inboxOf(beta)[issue]
	if untouched.Revision != betaItems[issue].Revision || untouched.TaskID != "" {
		t.Fatal("Alpha changed Beta's item", untouched)
	}
	expect(convert(edited, "cross-project-back"), 404, nil)
	var second task.Receipt
	expect(convert(untouched, "accept-beta"), 202, &second)
	if second.TaskID == accepted.TaskID || second.RunID == accepted.RunID {
		t.Fatal("projects share a task")
	}
	count(1, tasksByProject, alpha)
	count(1, tasksByProject, beta)
	count(2, "SELECT count(*) FROM inbox_task_links")
}
