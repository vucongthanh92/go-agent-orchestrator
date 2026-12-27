//go:build darwin || linux

package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

// Live GitHub mutation requires explicit opt-in and a loopback test database.
// Ordinary unit/race runs never install extensions, create hooks/issues or call models.
func TestGitHubForwardSmoke(t *testing.T) {
	if os.Getenv("GH_FORWARD_SMOKE") != "1" {
		t.Skip("explicit authorized GitHub forwarding smoke only")
	}
	const repo = "vucongthanh92/go-agent-orchestrator"
	if os.Getenv("GH_FORWARD_SMOKE_REPO") != repo {
		t.Fatal("explicit fixture repository required")
	}
	u, err := url.Parse(os.Getenv("GH_FORWARD_SMOKE_DATABASE_URL"))
	if err != nil || (u.Scheme != "postgresql" && u.Scheme != "postgres") || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") || u.Query().Get("search_path") != "" {
		t.Fatal("loopback test database without schema override required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	gh := func(ctx context.Context, input []byte, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Env = quietGHEnvironment()
		cmd.Stdin = bytes.NewReader(input)
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = io.Discard
		if err := cmd.Run(); err != nil {
			return nil, errors.New("GitHub operation failed; raw output withheld")
		}
		return output.Bytes(), nil
	}
	type hook struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	listHooks := func(c context.Context) ([]hook, error) {
		raw, err := gh(c, nil, "api", "--paginate", "--slurp", "repos/"+repo+"/hooks")
		if err != nil {
			return nil, err
		}
		var pages [][]hook
		err = json.Unmarshal(raw, &pages)
		var hooks []hook
		for _, page := range pages {
			hooks = append(hooks, page...)
		}
		return hooks, err
	}
	hooks, err := listHooks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before := map[int64]bool{}
	for _, h := range hooks {
		before[h.ID] = true
		if h.Name == "cli" {
			t.Fatal("existing development forwarder; refusing to replace")
		}
	}
	var metadata struct {
		ID int64 `json:"id"`
	}
	raw, err := gh(ctx, nil, "api", "repos/"+repo)
	if err != nil || json.Unmarshal(raw, &metadata) != nil || metadata.ID == 0 {
		t.Fatal("repository metadata unavailable")
	}
	var head struct {
		SHA string `json:"sha"`
	}
	raw, err = gh(ctx, nil, "api", "repos/"+repo+"/commits/main")
	if err != nil || json.Unmarshal(raw, &head) != nil || !shaPattern.MatchString(head.SHA) {
		t.Fatal("immutable base unavailable")
	}
	base, closeBase, err := postgres.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("agent_orchestrator_test_ghforward_%d", time.Now().UnixNano())
	evidence := map[string]any{"repository": repo, "schema": schema, "model_calls": 0, "worker_started": false}
	var dbClose func() error
	var public, private *httptest.Server
	var forward *exec.Cmd
	var forwardDone chan struct{}
	var createdHook int64
	var fixture struct {
		ID     int64  `json:"id"`
		Number int    `json:"number"`
		URL    string `json:"html_url"`
	}
	t.Cleanup(func() {
		cleanup, c := context.WithTimeout(context.Background(), 35*time.Second)
		defer c()
		if forward != nil && forward.Process != nil {
			_ = syscall.Kill(-forward.Process.Pid, syscall.SIGINT)
			select {
			case <-forwardDone:
			case <-time.After(3 * time.Second):
				_ = syscall.Kill(-forward.Process.Pid, syscall.SIGKILL)
				select {
				case <-forwardDone:
				case <-time.After(2 * time.Second):
					t.Error("forwarder wait unconfirmed")
				}
			}
			for range 30 {
				if errors.Is(syscall.Kill(-forward.Process.Pid, 0), syscall.ESRCH) {
					evidence["forwarder_stopped"] = true
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if evidence["forwarder_stopped"] != true {
				t.Error("forwarder process group stop unconfirmed")
			}
		}
		if createdHook != 0 {
			remaining, e := listHooks(cleanup)
			if e != nil {
				t.Error("hook cleanup inspection failed")
			} else {
				for _, h := range remaining {
					if h.ID == createdHook {
						if _, e := gh(cleanup, nil, "api", "--method", "DELETE", fmt.Sprintf("repos/%s/hooks/%d", repo, createdHook)); e != nil {
							t.Error("test-owned hook cleanup failed")
						}
					}
				}
				remaining, e = listHooks(cleanup)
				if e == nil {
					evidence["test_hook_removed"] = true
					for _, h := range remaining {
						if h.ID == createdHook {
							evidence["test_hook_removed"] = false
							t.Error("test-owned hook remains")
						}
					}
				} else {
					t.Error("hook cleanup verification failed")
				}
			}
		}
		if fixture.Number != 0 {
			body := []byte(`{"state":"closed","state_reason":"not_planned"}`)
			if _, e := gh(cleanup, body, "api", "--method", "PATCH", fmt.Sprintf("repos/%s/issues/%d", repo, fixture.Number), "--input", "-"); e != nil {
				t.Error("fixture issue cleanup failed")
			} else {
				evidence["fixture_issue_closed"] = true
			}
		}
		if public != nil {
			public.Close()
		}
		if private != nil {
			private.Close()
		}
		if dbClose != nil {
			_ = dbClose()
		}
		if e := base.WithContext(cleanup).Exec("DROP SCHEMA IF EXISTS " + pgx.Identifier{schema}.Sanitize() + " CASCADE").Error; e != nil {
			t.Error("test schema cleanup failed")
		} else {
			evidence["schema_removed"] = true
		}
		_ = closeBase()
		evidence["passed"] = !t.Failed()
		if path := os.Getenv("GH_FORWARD_SMOKE_EVIDENCE"); path != "" {
			encoded, _ := json.MarshalIndent(evidence, "", "  ")
			if os.WriteFile(path, encoded, 0600) != nil {
				t.Error("evidence write failed")
			}
		}
	})
	if _, err := postgres.Migrate(ctx, base, schema); err != nil {
		t.Fatal("test migration failed")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, closeDB, err := postgres.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	dbClose = closeDB
	source := incomingSource("github")
	source.ContainerID = strconv.FormatInt(metadata.ID, 10)
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	source.Secret = []byte(hex.EncodeToString(random))
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	token := hex.EncodeToString(random)
	for _, query := range []string{
		"INSERT INTO organizations(id,name) VALUES('00000000-0000-0000-0000-000000000001','GitHub forward smoke')",
		"INSERT INTO users VALUES('" + source.OwnerID + "','synthetic-gh-forward-owner','Synthetic local owner')",
		"INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES('" + source.ProjectID + "','00000000-0000-0000-0000-000000000001','github','" + source.ContainerID + "','https://github.com/" + repo + "','main')",
		"INSERT INTO organization_members VALUES('00000000-0000-0000-0000-000000000001','" + source.OwnerID + "','admin')",
		"INSERT INTO project_members VALUES('" + source.ProjectID + "','" + source.OwnerID + "','project_lead')",
		"INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES('" + source.ProjectID + "','" + source.OwnerID + "',10)",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal("synthetic bootstrap failed")
		}
	}
	if err := db.Exec("INSERT INTO policy_versions(id,project_id,revision,config_json,digest,created_by) VALUES(gen_random_uuid(),?,1,'{}',?,?)", source.ProjectID, inbox.Digest([]byte("{}")), source.OwnerID).Error; err != nil {
		t.Fatal(err)
	}
	tokenDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	if err := db.Exec("INSERT INTO api_tokens(digest,user_id,expires_at) VALUES(?,?,clock_timestamp()+interval '1 hour')", tokenDigest, source.OwnerID).Error; err != nil {
		t.Fatal(err)
	}
	store := postgres.Incoming{DB: db}
	if err := store.RegisterSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	handler, err := NewIngress(store, []inbox.Source{source})
	if err != nil {
		t.Fatal(err)
	}
	type captured struct {
		body   []byte
		header http.Header
		status int
	}
	var captureMu sync.Mutex
	var deliveries []captured
	public = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, e := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
		if e != nil {
			w.WriteHeader(400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		writer := &smokeResponse{ResponseWriter: w}
		handler.ServeHTTP(writer, r)
		if r.Header.Get("X-GitHub-Event") == "issues" && writer.status == 202 {
			headers := make(http.Header)
			for _, key := range []string{"Content-Type", "X-Hub-Signature-256", "X-GitHub-Delivery", "X-GitHub-Event"} {
				headers.Set(key, r.Header.Get(key))
			}
			captureMu.Lock()
			deliveries = append(deliveries, captured{body, headers, writer.status})
			captureMu.Unlock()
		}
	}))
	private = httptest.NewServer(NewTeam(db))
	client := &http.Client{Timeout: 5 * time.Second}
	request := func(method, path string, body []byte, headers http.Header) (int, []byte) {
		r, e := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		r.Header = headers
		response, e := client.Do(r)
		if e != nil {
			t.Fatal("local request failed")
		}
		defer response.Body.Close()
		result, e := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		if e != nil {
			t.Fatal(e)
		}
		return response.StatusCode, result
	}
	endpoint := public.URL + "/webhooks/github/" + source.ID
	if status, _ := request("POST", endpoint, []byte(`{}`), http.Header{"Content-Type": []string{"application/json"}}); status != 401 {
		t.Fatal("unsigned delivery accepted")
	}
	evidence["unsigned_status"] = 401
	if status, _ := request("GET", public.URL+"/v1/projects/"+source.ProjectID+"/inbox", nil, http.Header{"Authorization": []string{"Bearer " + token}}); status != 404 {
		t.Fatal("public ingress exposed private API")
	}
	evidence["public_admin_status"] = 404
	var output smokeLog
	forward = exec.CommandContext(ctx, "gh", "webhook", "forward", "--repo", repo, "--events", "issues", "--url", endpoint, "--secret", string(source.Secret))
	forward.Env = quietGHEnvironment()
	forward.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	forward.Stdout = io.Discard
	forward.Stderr = &output
	forward.Cancel = func() error { return syscall.Kill(-forward.Process.Pid, syscall.SIGKILL) }
	if err := forward.Start(); err != nil {
		t.Fatal("forwarder start failed")
	}
	forwardDone = make(chan struct{})
	go func() { _ = forward.Wait(); close(forwardDone) }()
	deadline := time.Now().Add(25 * time.Second)
	for !output.ready() && time.Now().Before(deadline) {
		select {
		case <-forwardDone:
			t.Fatal("forwarder exited before readiness; output withheld")
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !output.ready() {
		t.Fatal("forwarder readiness timed out")
	}
	hooks, err = listHooks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hooks {
		if h.Name == "cli" && !before[h.ID] {
			if createdHook != 0 {
				t.Fatal("ambiguous hook ownership")
			}
			createdHook = h.ID
		}
	}
	if createdHook == 0 {
		t.Fatal("test-owned hook not found")
	}
	evidence["hook_id"] = createdHook
	title := "fixture: issue #44 signed gh-forward smoke " + strconv.FormatInt(time.Now().UnixNano(), 10)
	body, _ := json.Marshal(map[string]string{"title": title, "body": "Synthetic webhook acceptance for #44. Import into an isolated local Inbox and explicitly create one queued task. No implementation, worker, model call or publication is requested."})
	raw, err = gh(ctx, body, "api", "--method", "POST", "repos/"+repo+"/issues", "--input", "-")
	if err != nil {
		// Reconcile an ambiguous create exactly once; never blindly create again.
		raw, e := gh(ctx, nil, "api", "repos/"+repo+"/issues?state=all&per_page=100")
		var candidates []struct {
			ID     int64  `json:"id"`
			Number int    `json:"number"`
			URL    string `json:"html_url"`
			Title  string `json:"title"`
		}
		if e == nil && json.Unmarshal(raw, &candidates) == nil {
			for _, c := range candidates {
				if c.Title == title {
					fixture.ID, fixture.Number, fixture.URL = c.ID, c.Number, c.URL
				}
			}
		}
		if fixture.Number == 0 {
			t.Fatal("issue creation ambiguous; reconcile unique fixture title before retry")
		}
	} else if json.Unmarshal(raw, &fixture) != nil || fixture.Number == 0 {
		t.Fatal("invalid fixture issue receipt")
	}
	evidence["issue_url"] = fixture.URL
	t.Logf("fixture issue: %s", fixture.URL)
	auth := http.Header{"Authorization": []string{"Bearer " + token}}
	var item inbox.Item
	deadline = time.Now().Add(50 * time.Second)
	for time.Now().Before(deadline) {
		status, raw := request("GET", private.URL+"/v1/projects/"+source.ProjectID+"/inbox", nil, auth)
		var response struct {
			Items []inbox.Item `json:"items"`
		}
		if status != 200 || json.Unmarshal(raw, &response) != nil {
			t.Fatal("private Inbox unavailable")
		}
		for _, i := range response.Items {
			if i.ExternalID == strconv.FormatInt(fixture.ID, 10) {
				item = i
			}
		}
		if item.ID != "" {
			break
		}
		select {
		case <-forwardDone:
			t.Fatal("forwarder stopped before issue delivery")
		default:
		}
		time.Sleep(250 * time.Millisecond)
	}
	if item.ID == "" || item.NeedsSync {
		t.Fatal("real issue not received as an unambiguous Inbox item")
	}
	var snapshot inbox.Change
	if json.Unmarshal(item.Snapshot, &snapshot) != nil || snapshot.Title != title || snapshot.URL != fixture.URL {
		t.Fatal("source snapshot mismatch")
	}
	var realDelivery captured
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		captureMu.Lock()
		for _, delivery := range deliveries {
			var event struct {
				Issue struct {
					ID int64 `json:"id"`
				} `json:"issue"`
			}
			if json.Unmarshal(delivery.body, &event) == nil && event.Issue.ID == fixture.ID {
				realDelivery = delivery
				break
			}
		}
		captureMu.Unlock()
		if len(realDelivery.body) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if realDelivery.status != 202 || !inbox.VerifySignature(realDelivery.body, realDelivery.header.Get("X-Hub-Signature-256"), source.Secret) {
		t.Fatal("signed real delivery not confirmed")
	}
	evidence["real_delivery_status"] = realDelivery.status
	evidence["delivery_id"] = realDelivery.header.Get("X-GitHub-Delivery")
	if status, _ := request("POST", endpoint, realDelivery.body, realDelivery.header.Clone()); status != 202 {
		t.Fatal("signed redelivery failed")
	}
	if status, _ := request("POST", endpoint, append(append([]byte(nil), realDelivery.body...), byte(' ')), realDelivery.header.Clone()); status != 401 {
		t.Fatal("tampered signed payload accepted")
	}
	evidence["tampered_status"] = 401
	var count int64
	if db.Table("tasks").Count(&count).Error != nil || count != 0 {
		t.Fatal("issue delivery created a task automatically")
	}
	evidence["tasks_before_explicit_create"] = count
	payload, _ := json.Marshal(map[string]any{"accepted_revision": item.Revision, "task": task.Intake{BaseSHA: head.SHA}})
	createHeaders := auth.Clone()
	createHeaders.Set("Content-Type", "application/json")
	createHeaders.Set("Idempotency-Key", "gh-forward-smoke")
	var accepted task.Receipt
	for range 2 {
		status, raw := request("POST", private.URL+"/v1/projects/"+source.ProjectID+"/inbox/"+item.ID+"/tasks", payload, createHeaders.Clone())
		var receipt task.Receipt
		if status != 202 || json.Unmarshal(raw, &receipt) != nil || receipt.State != "QUEUED" {
			t.Fatal("explicit task conversion failed")
		}
		if accepted.TaskID != "" && receipt != accepted {
			t.Fatal("task replay changed identity")
		}
		accepted = receipt
	}
	if db.Table("tasks").Count(&count).Error != nil || count != 1 {
		t.Fatal("duplicate task creation")
	}
	if db.Table("runs").Where("worker_id IS NOT NULL").Count(&count).Error != nil || count != 0 {
		t.Fatal("worker claimed synthetic task")
	}
	if db.Table("live_operations").Count(&count).Error != nil || count != 0 {
		t.Fatal("unexpected model/runtime operation")
	}
	evidence["inbox_item_id"], evidence["accepted_revision"], evidence["task_id"], evidence["run_id"] = item.ID, item.Revision, accepted.TaskID, accepted.RunID
	evidence["task_state"] = accepted.State
	evidence["task_replay_same_receipt"] = true
	t.Log("verified signed issue → Inbox → one queued task; no worker/model started")
}

type smokeResponse struct {
	http.ResponseWriter
	status int
}

func (w *smokeResponse) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

type smokeLog struct {
	mu   sync.Mutex
	data []byte
}

func (l *smokeLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.data) < 32768 {
		n := 32768 - len(l.data)
		if n > len(p) {
			n = len(p)
		}
		l.data = append(l.data, p[:n]...)
	}
	return len(p), nil
}
func (l *smokeLog) ready() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Contains(l.data, []byte("Forwarding Webhook events from GitHub..."))
}
func quietGHEnvironment() []string {
	var result []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GH_DEBUG=") {
			result = append(result, e)
		}
	}
	return result
}
