package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

func TestDurableIncomingInbox(t *testing.T) {
	dsn := os.Getenv("INBOX_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_inbox_* schema")
	}
	db, closeDB, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if db.Raw("SELECT current_schema()").Row().Scan(&schema) != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_inbox_") {
		t.Fatal("unexpected schema")
	}
	source := incomingSource("github")
	jiraSource := incomingSource("jira")
	jiraSource.ID = "00000000-0000-0000-0000-000000000045"
	const outsider = "00000000-0000-0000-0000-000000000008"
	const viewer = "00000000-0000-0000-0000-000000000009"
	for _, query := range []string{
		"INSERT INTO project_members VALUES ('" + source.ProjectID + "','" + source.OwnerID + "','project_lead')",
		"INSERT INTO users VALUES ('" + outsider + "','incoming-outsider','Outside'),('" + viewer + "','incoming-viewer','Viewer')",
		"INSERT INTO project_members VALUES ('" + source.ProjectID + "','" + viewer + "','viewer')",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := postgres.Incoming{DB: db}
	for _, s := range []inbox.Source{source, jiraSource, source} {
		if err := store.RegisterSource(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
	forged := source
	forged.OwnerID = viewer
	if store.RegisterSource(t.Context(), forged) == nil {
		t.Fatal("viewer rebound a source")
	}
	makeIngress := func() http.Handler {
		h, err := NewIngress(postgres.Incoming{DB: db}, []inbox.Source{source, jiraSource})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	public := httptest.NewServer(makeIngress())
	defer public.Close()
	send := func(s inbox.Source, id string, raw []byte, signatureOK bool) int {
		r, err := http.NewRequestWithContext(t.Context(), "POST", public.URL+"/webhooks/"+s.Provider+"/"+s.ID, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		sig, delivery := "X-Hub-Signature-256", "X-GitHub-Delivery"
		if s.Provider == "jira" {
			sig, delivery = "X-Hub-Signature", "X-Atlassian-Webhook-Identifier"
		}
		r.Header.Set(sig, signIncoming(raw, s.Secret))
		r.Header.Set(delivery, id)
		r.Header.Set("X-GitHub-Event", "issues")
		if !signatureOK {
			r.Header.Set(sig, "sha256="+strings.Repeat("0", 64))
		}
		response, err := public.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		return response.StatusCode
	}
	var initialTasks, initialRuns int64
	db.Table("tasks").Count(&initialTasks)
	db.Table("runs").Count(&initialRuns)
	raw := githubIncoming("First request", "2026-12-28T12:00:00Z")
	if code := send(source, "invalid", raw, false); code != 401 {
		t.Fatalf("invalid signature %d", code)
	}
	if code := send(source, "delivery-1", raw, true); code != 202 {
		t.Fatalf("receive %d", code)
	}
	public.Close()
	public = httptest.NewServer(makeIngress())
	defer public.Close()
	if code := send(source, "delivery-1", raw, true); code != 202 {
		t.Fatalf("restart replay %d", code)
	}
	changed := githubIncoming("Changed request", "2026-12-28T12:00:00Z")
	if code := send(source, "delivery-1", changed, true); code != 409 {
		t.Fatalf("changed delivery %d", code)
	}
	if code := send(source, "delivery-2", changed, true); code != 202 {
		t.Fatalf("same time %d", code)
	}
	var item inbox.Item
	if err := db.Table("inbox_items").Where("source_id=?", source.ID).Take(&item).Error; err != nil || !item.NeedsSync {
		t.Fatalf("same-time ambiguity not marked: %+v %v", item, err)
	}
	tasks := postgres.Tasks{DB: db, TeamAccess: true}
	input := task.Intake{BaseSHA: strings.Repeat("b", 40)}
	if _, err := tasks.CreateInboxTask(t.Context(), source.ProjectID, source.OwnerID, item.ID, item.Revision, "create", input); err == nil {
		t.Fatal("ambiguous head converted")
	}
	newest := githubIncoming("Newest request", "2026-12-28T12:00:02Z")
	if send(source, "delivery-3", newest, true) != 202 || send(source, "delivery-4", raw, true) != 202 || send(jiraSource, "jira-1", jiraIncoming(), true) != 202 {
		t.Fatal("source update failed")
	}
	var deliveryCount int64
	db.Table("incoming_deliveries").Count(&deliveryCount)
	if deliveryCount != 5 {
		t.Fatalf("delivery dedup %d", deliveryCount)
	}
	var nowTasks, nowRuns int64
	db.Table("tasks").Count(&nowTasks)
	db.Table("runs").Count(&nowRuns)
	if nowTasks != initialTasks || nowRuns != initialRuns {
		t.Fatal("webhook started work")
	}
	items, err := tasks.Inbox(t.Context(), source.ProjectID, source.OwnerID, "")
	if err != nil || len(items) != 2 {
		t.Fatalf("Inbox %d %v", len(items), err)
	}
	if _, err := tasks.Inbox(t.Context(), source.ProjectID, outsider, ""); err == nil {
		t.Fatal("outside Inbox access")
	}
	if _, err := tasks.CreateInboxTask(t.Context(), source.ProjectID, source.OwnerID, item.ID, item.Revision, "create", input); err == nil {
		t.Fatal("stale revision converted")
	}
	for _, i := range items {
		if i.SourceID == source.ID {
			item = i
		}
	}
	if item.NeedsSync || !bytes.Contains(item.Snapshot, []byte("Newest request")) {
		t.Fatal("older delivery replaced newest or left conflict")
	}
	if err := db.Exec("UPDATE inbox_revisions SET snapshot=jsonb_set(snapshot,'{title}',?::jsonb) WHERE item_id=? AND revision=?", `"Tampered source"`, item.ID, item.Revision).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.CreateInboxTask(t.Context(), source.ProjectID, source.OwnerID, item.ID, item.Revision, "create", input); err == nil {
		t.Fatal("changed persisted snapshot accepted under old digest")
	}
	if err := db.Exec("UPDATE inbox_revisions SET snapshot=?::jsonb WHERE item_id=? AND revision=?", string(item.Snapshot), item.ID, item.Revision).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	receipts := make(chan task.Receipt, 6)
	failures := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := tasks.CreateInboxTask(t.Context(), source.ProjectID, source.OwnerID, item.ID, item.Revision, "create", input)
			receipts <- r
			failures <- e
		}()
	}
	wg.Wait()
	close(receipts)
	close(failures)
	for e := range failures {
		if e != nil {
			t.Fatal(e)
		}
	}
	var accepted task.Receipt
	for r := range receipts {
		if accepted.TaskID != "" && accepted != r {
			t.Fatal("concurrent task duplicates")
		}
		accepted = r
	}
	db.Table("tasks").Count(&nowTasks)
	if nowTasks != initialTasks+1 {
		t.Fatalf("task count %d", nowTasks)
	}
	for _, identity := range []struct{ id, token string }{{source.OwnerID, strings.Repeat("a", 40)}, {outsider, strings.Repeat("b", 40)}, {viewer, strings.Repeat("c", 40)}} {
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(identity.token)))
		if err := db.Exec("INSERT INTO api_tokens(digest,user_id,expires_at) VALUES(?,?,clock_timestamp()+interval '1 hour')", digest, identity.id).Error; err != nil {
			t.Fatal(err)
		}
	}
	private := NewTeam(db)
	for _, tc := range []struct {
		method, path, token string
		code                int
	}{
		{"GET", "/v1/projects/" + source.ProjectID + "/inbox", strings.Repeat("a", 40), 200},
		{"GET", "/v1/projects/" + source.ProjectID + "/inbox", strings.Repeat("b", 40), 404},
		{"GET", "/v1/projects/" + source.ProjectID + "/inbox", "", 401},
		{"POST", "/v1/projects/" + source.ProjectID + "/inbox/" + item.ID + "/tasks", strings.Repeat("c", 40), 404},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		private.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("private scope %d: %s", w.Code, w.Body)
		}
	}
	request, _ := json.Marshal(map[string]any{"accepted_revision": item.Revision, "task": input})
	r := httptest.NewRequest("POST", "/v1/projects/"+source.ProjectID+"/inbox/"+item.ID+"/tasks", bytes.NewReader(request))
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 40))
	r.Header.Set("Idempotency-Key", "create")
	w := httptest.NewRecorder()
	private.ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatalf("task replay %d: %s", w.Code, w.Body)
	}
	if send(source, "delivery-5", githubIncoming("Later external edit", "2026-12-28T12:00:03Z"), true) != 202 {
		t.Fatal("post-task edit failed")
	}
	var payload []byte
	if err := db.Table("task_intake").Select("request_payload").Where("task_id=?", accepted.TaskID).Row().Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(payload, []byte("Newest request")) || bytes.Contains(payload, []byte("Later external edit")) {
		t.Fatal("accepted source snapshot was mutated")
	}
	if err := db.Table("incoming_sources").Where("id=?", source.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if send(source, "disabled", raw, true) != 503 {
		t.Fatal("disabled source acknowledged")
	}
}
