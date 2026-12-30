package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/sourcesync"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"gorm.io/gorm"
)

type syncTransport struct {
	numbers   []int
	tokens    []string
	rateLimit bool
}

func (f *syncTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := &http.Response{StatusCode: 200, Header: http.Header{}}
	var body string
	const gitRoot = "https://api.github.com/repos/fixture/public"
	jiraPath := "/ex/jira/" + fixtureCloudID + "/rest/api/3"
	switch {
	case r.URL.String() == "https://api.github.com/repositories/701":
		body = `{"id":701,"full_name":"fixture/public","html_url":"https://github.com/fixture/public","default_branch":"main"}`
	case r.URL.String() == gitRoot+"/issues?state=all&sort=created&direction=desc&per_page=1":
		body = `[{"number":12}]`
	case strings.HasPrefix(r.URL.String(), gitRoot+"/issues/"):
		var number int
		if _, err := fmt.Sscan(strings.TrimPrefix(r.URL.String(), gitRoot+"/issues/"), &number); err != nil {
			return nil, err
		}
		f.numbers = append(f.numbers, number)
		switch number {
		case 1, 11, 12:
			body = fmt.Sprintf(`{"id":%d,"number":%d,"title":"Closed fixture","state":"closed","updated_at":"2026-12-28T12:00:00Z","repository_url":%q}`, number+500, number, gitRoot)
			if number == 12 && f.rateLimit {
				reply.StatusCode = 429
				reply.Header.Set("Retry-After", "120")
			}
		case 2:
			body = fmt.Sprintf(`{"number":2,"repository_url":%q,"pull_request":{}}`, gitRoot)
		case 7:
			body = fmt.Sprintf(`{"id":456,"number":7,"title":"Owner signed request","body":"Synthetic request","state":"open","updated_at":"2026-12-28T12:00:00Z","repository_url":%q}`, gitRoot)
		default:
			reply.StatusCode = 404
		}
	case r.URL.Host == "api.atlassian.com" && r.URL.Path == jiraPath+"/serverInfo":
		body = `{"baseUrl":"https://fixture.atlassian.net"}`
	case r.URL.Host == "api.atlassian.com" && r.URL.Path == jiraPath+"/project/10001":
		body = `{"id":"10001"}`
	case r.URL.Host == "api.atlassian.com" && r.URL.Path == jiraPath+"/search/jql":
		if r.URL.Query().Get("jql") != "project = 10001 ORDER BY key ASC" {
			return nil, fmt.Errorf("unexpected Jira sync scope")
		}
		token := r.URL.Query().Get("nextPageToken")
		f.tokens = append(f.tokens, token)
		const issue = `{"id":"%s","key":"FIX-%s","fields":{"project":{"id":"10001"},"summary":"Jira fixture","description":{"type":"doc","content":[]},"status":{"name":"Done"},"updated":"2026-12-28T12:00:00.000+0000"}}`
		switch token {
		case "":
			body = fmt.Sprintf(`{"issues":[%s],"nextPageToken":"next-synthetic","isLast":false}`, fmt.Sprintf(issue, "600", "1"))
		case "next-synthetic":
			body = fmt.Sprintf(`{"issues":[%s],"isLast":true}`, fmt.Sprintf(issue, "601", "2"))
		default:
			return nil, fmt.Errorf("unexpected Jira cursor")
		}
	default:
		return nil, fmt.Errorf("unexpected fixture endpoint")
	}
	reply.Body = io.NopCloser(strings.NewReader(body))
	return reply, nil
}

func testTaskSourceSyncResume(t *testing.T, db *gorm.DB, dsn string, store postgres.GitHubOwner, project, user, sourceID string) {
	t.Helper()
	ctx := t.Context()
	fake := &syncTransport{}
	jiraConnections, err := jira.NewConnections(strings.NewReader(`[{"cloud_id":"`+fixtureCloudID+`","email":"fixture@example.test","token":"offline-jira-token"}]`), fake)
	if err != nil {
		t.Fatal(err)
	}
	service := sourcesync.Service{Store: store, GitHub: gh.OAuth{Transport: fake}, Jira: jiraConnections}
	resume := func() sourcesync.Service {
		t.Helper()
		pool, closePool, err := postgres.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = closePool() })
		restarted := service
		restarted.Store = postgres.GitHubOwner{DB: pool, Vault: store.Vault}
		return restarted
	}
	execute := func(worker sourcesync.Service) {
		t.Helper()
		if err := worker.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sql := func(query string, values ...any) {
		t.Helper()
		if err := db.Exec(query, values...).Error; err != nil {
			t.Fatal(err)
		}
	}
	readJob := func(provider string) postgres.TaskSourceSyncJob {
		t.Helper()
		var job postgres.TaskSourceSyncJob
		if err := db.Table("task_source_sync").Where("project_id=? AND provider=?", project, provider).Take(&job).Error; err != nil {
			t.Fatal(err)
		}
		return job
	}
	count := func(query *gorm.DB, want int64) {
		t.Helper()
		var total int64
		if err := query.Count(&total).Error; err != nil || total != want {
			t.Fatalf("expected %d rows, got %d: %v", want, total, err)
		}
	}
	githubItems := db.Table("inbox_items").Where("source_id=?", sourceID)
	execute(service)
	job := readJob("github")
	if job.CursorAfter != 10 || job.CursorThrough != 12 {
		t.Fatal("first checkpoint not durable", job)
	}
	count(githubItems, 2)
	abandoned, err := store.ClaimTaskSourceSync(ctx)
	if err != nil || abandoned.ID != job.ID {
		t.Fatal("could not claim second page", err)
	}
	if duplicate, err := store.ClaimTaskSourceSync(ctx); err != nil || duplicate.ID != "" {
		t.Fatal("overlapping claim could process the same page", duplicate, err)
	}
	sql("UPDATE task_source_sync SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?", job.ID)
	restarted := resume()
	fake.rateLimit = true
	execute(restarted)
	if current := readJob("github"); current.CursorAfter != 10 || current.Fence <= abandoned.Fence {
		t.Fatal("failed page advanced cursor or reused fence", current)
	}
	count(githubItems, 2)
	var delay float64
	if err := db.Raw("SELECT EXTRACT(EPOCH FROM next_at-clock_timestamp()) FROM task_source_sync WHERE id=?", job.ID).Row().Scan(&delay); err != nil || delay < 110 {
		t.Fatal("provider retry delay not honored", delay, err)
	}
	if len(fake.numbers) != 12 || fake.numbers[10] != 11 || fake.numbers[11] != 12 {
		t.Fatal("restart did not resume at the persisted cursor", fake.numbers)
	}
	binding, err := store.ManualTaskRepository(ctx, project, user)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CommitTaskSourceBatch(ctx, abandoned, binding, inbox.SyncBatch{Origin: gh.IssueOrigin, Done: true}); err == nil {
		t.Fatal("abandoned claim could still commit")
	}
	sql("UPDATE task_source_sync SET next_at=clock_timestamp() WHERE id=?", job.ID)
	fake.rateLimit = false
	execute(restarted)
	count(githubItems, 4)
	if current := readJob("github"); current.CursorAfter != 0 || current.CursorThrough != 0 {
		t.Fatal("completed sweep did not reset cursor", current)
	}
	if err := store.ControlTaskSourceSync(ctx, project, user, "github", true, nil); err != nil {
		t.Fatal(err)
	}
	execute(restarted)
	execute(restarted)
	count(githubItems, 4)
	count(db.Table("inbox_revisions r").Joins("JOIN inbox_items i ON i.id=r.item_id").Where("i.source_id=?", sourceID), 4)

	periodic := true
	if err := store.ControlTaskSourceSync(ctx, project, user, "jira", false, &periodic); err != nil {
		t.Fatal(err)
	}
	execute(service)
	if job := readJob("jira"); job.CursorToken != "next-synthetic" {
		t.Fatal("Jira continuation not stored", job)
	}
	execute(resume())
	if len(fake.tokens) != 2 || fake.tokens[0] != "" || fake.tokens[1] != "next-synthetic" {
		t.Fatal("Jira provider cursor did not survive restart", fake.tokens)
	}
	count(db.Table("inbox_items i").Joins("JOIN incoming_sources s ON s.id=i.source_id").Where("s.project_id=? AND s.provider='jira'", project), 2)
	count(db.Table("tasks"), 3)
}
