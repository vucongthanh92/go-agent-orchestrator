package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func TestDurableFullFlow(t *testing.T) {
	runFullFlow(t, false)
}

func TestChangedPRHeadInvalidatesEvidence(t *testing.T) {
	if os.Getenv("FULLFLOW_GITHUB_REPO") != "" {
		t.Skip("changed-head injection uses only the GitHub fixture")
	}
	runFullFlow(t, true)
}

func runFullFlow(t *testing.T, tamper bool) {
	dsn := os.Getenv("FULLFLOW_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires agent_orchestrator_test_fullflow_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_fullflow_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const user = "00000000-0000-0000-0000-000000000002"
	token := strings.Repeat("t", 40)
	repository := "test/fixture-repo"
	baseSHA := strings.Repeat("a", 40)
	var api github.API = &fixtureGitHub{base: baseSHA}
	if live := os.Getenv("FULLFLOW_GITHUB_REPO"); live != "" {
		repository = live
		binary, err := exec.LookPath("gh")
		if err != nil {
			t.Fatal(err)
		}
		api = github.CLI{Binary: binary}
		var base struct{ SHA string }
		if err := api.Call(ctx, "GET", "repos/"+repository+"/commits/main", nil, &base); err != nil {
			t.Fatal(err)
		}
		baseSHA = base.SHA
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
	for _, query := range []string{
		"UPDATE runs SET state='NEEDS_HUMAN'",
		"INSERT INTO project_members VALUES ('" + project + "','" + user + "','project_lead')",
		"INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES ('" + project + "','" + user + "',3)",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("UPDATE projects SET canonical_url=? WHERE id=?", "https://github.com/"+repository, project).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO api_tokens(digest,user_id,expires_at) VALUES (?,?::text::uuid,clock_timestamp()+interval '1 hour')", digest, user).Error; err != nil {
		t.Fatal(err)
	}
	handler := NewTeam(db)
	request := func(method, path string, input any, code int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", "fullflow")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %s => %d %s", method, path, w.Code, w.Body)
		}
		return w
	}
	response := request("POST", "/v1/projects/"+project+"/tasks", task.Intake{FixtureID: "duplicate-credit-v1", Title: "Duplicate credit fixture", Description: "Synthetic approved fixture", BaseSHA: baseSHA}, 202)
	var receipt task.Receipt
	if json.Unmarshal(response.Body.Bytes(), &receipt) != nil {
		t.Fatal("bad receipt")
	}
	dispatch := func(instance string) {
		t.Helper()
		w := worker.Worker{Store: postgres.Leases{DB: db, EnforceQuota: true}, ID: instance, LeaseSeconds: 30, Heartbeat: time.Second}
		found, err := w.RunOnce(ctx, (postgres.FixturePipeline{DB: db, WorkerID: instance}).Execute)
		if err != nil || !found {
			t.Fatalf("dispatch %s found=%t err=%v", instance, found, err)
		}
	}
	status := func() task.RunStatus {
		w := request("GET", "/v1/runs/"+receipt.RunID, nil, 200)
		var result task.RunStatus
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	dispatch("planner")
	request("GET", "/v1/runs/"+receipt.RunID+"/proposal", nil, 200)
	run := status()
	if run.State != "WAITING_PLAN_APPROVAL" || run.PlanDigest == nil {
		t.Fatalf("invalid plan state %+v", run)
	}
	approve := task.Approval{Kind: "plan", Decision: "approved", ExpectedVersion: run.StateVersion, BaseSHA: run.BaseSHA, PlanDigest: *run.PlanDigest, PolicyDigest: run.PolicyDigest}
	request("POST", "/v1/runs/"+receipt.RunID+"/approvals", approve, 200)
	request("POST", "/v1/runs/"+receipt.RunID+"/approvals", approve, 409)
	dispatch("test-author")
	request("GET", "/v1/runs/"+receipt.RunID+"/proposal", nil, 200)
	run = status()
	if run.State != "WAITING_TEST_APPROVAL" || run.TestsDigest == nil {
		t.Fatalf("invalid test state %+v", run)
	}
	approve.Kind = "tests"
	approve.ExpectedVersion = run.StateVersion
	approve.TestsDigest = *run.TestsDigest
	request("POST", "/v1/runs/"+receipt.RunID+"/approvals", approve, 200)
	dispatch("developer-and-independent-verification")
	run = status()
	if run.State != "READY_FOR_PR" || run.CandidateSHA == nil {
		t.Fatalf("invalid final state %+v", run)
	}
	evidenceResponse := request("GET", "/v1/runs/"+receipt.RunID+"/evidence", nil, 200)
	var evidence task.Evidence
	if json.Unmarshal(evidenceResponse.Body.Bytes(), &evidence) != nil || !evidence.Current {
		t.Fatal("current verification evidence unavailable")
	}
	request("GET", "/v1/runs/"+receipt.RunID+"/events", nil, 200)
	request("GET", "/v1/runs/"+receipt.RunID+"/artifacts", nil, 200)
	usage, err := (postgres.Team{DB: db}).Usage(ctx, project, user)
	if err != nil || usage.UsedUnits != 3 || usage.ReservedUnits != 0 {
		t.Fatalf("invalid usage %+v %v", usage, err)
	}
	if _, err := (postgres.Team{DB: db}).Reserve(ctx, project, user, "exhausted", 1); err == nil {
		t.Fatal("quota exhausted check failed")
	}
	approve.Kind = "publish"
	approve.ExpectedVersion = run.StateVersion
	approve.CandidateSHA = *run.CandidateSHA
	approve.Decision = "rejected"
	request("POST", "/v1/runs/"+receipt.RunID+"/publish", approve, 409)
	approve.Decision = "approved"
	request("POST", "/v1/runs/"+receipt.RunID+"/publish", approve, 202)
	request("POST", "/v1/runs/"+receipt.RunID+"/publish", approve, 202)
	store := postgres.Tasks{DB: db}
	prURL, err := store.PublishFixture(ctx, receipt.RunID, repository, api)
	if _, mock := api.(*fixtureGitHub); mock {
		if err == nil {
			t.Fatal("expected simulated lost publication response")
		}
		prURL, err = store.PublishFixture(ctx, receipt.RunID, repository, api)
	}
	if err != nil || prURL == "" {
		t.Fatalf("publication failed: %v", err)
	}
	replay, err := store.PublishFixture(ctx, receipt.RunID, repository, api)
	if err != nil || replay != prURL {
		t.Fatalf("publication replay failed: %v", err)
	}
	if got := status(); got.State != "PR_CREATED" {
		t.Fatalf("unexpected published state %s", got.State)
	}
	t.Logf("verified draft pull request %s", prURL)
	if tamper {
		api.(*fixtureGitHub).changed = true
		if _, err := store.PublishFixture(ctx, receipt.RunID, repository, api); err == nil {
			t.Fatal("changed PR head accepted")
		}
		got := status()
		if got.State != "NEEDS_HUMAN" || got.StopReason == nil || *got.StopReason != "PR_HEAD_CHANGED" {
			t.Fatalf("stale candidate not invalidated %+v", got)
		}
		response := request("GET", "/v1/runs/"+receipt.RunID+"/evidence", nil, 200)
		var evidence task.Evidence
		if json.Unmarshal(response.Body.Bytes(), &evidence) != nil || evidence.Current {
			t.Fatal("stale verification still current")
		}
		return
	}
	// A second independent user/project proves tenant scoping through HTTP.
	const secondUser = "00000000-0000-0000-0000-000000000018"
	const secondProject = "00000000-0000-0000-0000-000000000019"
	secondToken := strings.Repeat("s", 40)
	for _, query := range []string{
		"INSERT INTO users(id,external_subject,display_name) VALUES('" + secondUser + "','second-user','Second user')",
		"INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES('" + secondProject + "','00000000-0000-0000-0000-000000000001','fixture','second','https://example.invalid/second','main')",
		"INSERT INTO policy_versions(id,project_id,revision,config_json,digest,created_by) VALUES(gen_random_uuid(),'" + secondProject + "',1,'{}','second-policy','" + secondUser + "')",
		"INSERT INTO project_members VALUES('" + secondProject + "','" + secondUser + "','project_lead')",
		"INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES('" + secondProject + "','" + secondUser + "',3)",
		"INSERT INTO organization_members VALUES('00000000-0000-0000-0000-000000000001','" + user + "','admin')",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	secondDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(secondToken)))
	if err := db.Exec("INSERT INTO api_tokens(digest,user_id,expires_at) VALUES (?,?::text::uuid,clock_timestamp()+interval '1 hour')", secondDigest, secondUser).Error; err != nil {
		t.Fatal(err)
	}
	firstToken := token
	token = secondToken
	request("GET", "/v1/runs/"+receipt.RunID, nil, 404)
	for _, kind := range []string{"evidence", "artifacts", "events", "proposal"} {
		request("GET", "/v1/runs/"+receipt.RunID+"/"+kind, nil, 404)
	}
	request("POST", "/v1/runs/"+receipt.RunID+"/approvals", approve, 404)
	request("POST", "/v1/projects/"+project+"/tasks", task.Intake{Title: "Forbidden", Description: "Synthetic", BaseSHA: baseSHA}, 404)
	secondResponse := request("POST", "/v1/projects/"+secondProject+"/tasks", task.Intake{Title: "Second scoped task", Description: "Synthetic", BaseSHA: baseSHA}, 202)
	var secondReceipt task.Receipt
	if json.Unmarshal(secondResponse.Body.Bytes(), &secondReceipt) != nil || secondReceipt.TaskID == receipt.TaskID {
		t.Fatal("second tenant did not get its own task")
	}
	request("PUT", "/v1/me/preferences", map[string]bool{"notifications": false}, 200)
	token = firstToken
	request("GET", "/v1/tasks/"+secondReceipt.TaskID, nil, 404)
	request("PUT", "/v1/projects/"+project+"/members/"+secondUser, map[string]any{"role": "viewer", "limit_units": 0}, 200)
	token = secondToken
	request("GET", "/v1/runs/"+receipt.RunID, nil, 200)
	request("POST", "/v1/runs/"+receipt.RunID+"/cancel", nil, 404)
	request("PUT", "/v1/projects/"+project+"/members/"+secondUser, map[string]any{"role": "project_lead", "limit_units": 100}, 404)
	token = firstToken
	request("PUT", "/v1/projects/"+project+"/settings", map[string]any{"expected_revision": 1, "config": map[string]any{"enabled_profiles": []string{"fixture"}}}, 200)
	if got := status(); got.State != "NEEDS_HUMAN" {
		t.Fatalf("policy change did not invalidate run: %+v", got)
	}
	request("POST", "/v1/runs/"+receipt.RunID+"/approvals", approve, 409)
	request("PUT", "/v1/organizations/00000000-0000-0000-0000-000000000001/settings", map[string]any{"expected_revision": 0, "config": map[string]any{"enabled_profiles": []string{"fixture"}}}, 200)
	secret := []byte(strings.Repeat("w", 40))
	hook := NewWebhook(postgres.Tasks{DB: db}, WebhookConfig{Project: project, Owner: user, Repository: repository, Actor: "fixture-owner", BaseSHA: baseSHA, Secret: secret})
	hookBody, _ := json.Marshal(map[string]any{"action": "labeled", "repository": map[string]string{"full_name": repository}, "sender": map[string]string{"login": "fixture-owner"}, "issue": map[string]any{"number": 123, "title": "Synthetic webhook fixture", "body": "Synthetic fixture", "updated_at": "2026-12-24T00:00:00Z"}, "label": map[string]string{"name": "agent-ready"}})
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(hookBody)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	var hookTask string
	for _, delivery := range []string{"first-delivery", "first-delivery", "redelivered-event"} {
		r := httptest.NewRequest("POST", "/v1/integrations/github/webhook", bytes.NewReader(hookBody))
		r.Header.Set("X-GitHub-Event", "issues")
		r.Header.Set("X-GitHub-Delivery", delivery)
		r.Header.Set("X-Hub-Signature-256", signature)
		w := httptest.NewRecorder()
		hook.ServeHTTP(w, r)
		if w.Code != 202 {
			t.Fatalf("webhook failed %d %s", w.Code, w.Body)
		}
		var receipt task.Receipt
		if json.Unmarshal(w.Body.Bytes(), &receipt) != nil {
			t.Fatal("invalid webhook receipt")
		}
		if hookTask == "" {
			hookTask = receipt.TaskID
		}
		if hookTask != receipt.TaskID {
			t.Fatal("webhook redelivery duplicated task")
		}
	}
	blockedWorker := worker.Worker{Store: postgres.Leases{DB: db, EnforceQuota: true}, ID: "quota-blocked-worker", LeaseSeconds: 30, Heartbeat: time.Second}
	found, err := blockedWorker.RunOnce(ctx, func(context.Context, worker.Claim) (string, error) {
		t.Error("quota-exhausted work executed")
		return "NEEDS_HUMAN", nil
	})
	if err != nil || found {
		t.Fatalf("unexpected blocked dispatch %t %v", found, err)
	}
	var blockedState string
	if err := db.Table("runs").Select("state").Where("task_id=?", hookTask).Row().Scan(&blockedState); err != nil || blockedState != "NEEDS_HUMAN" {
		t.Fatalf("quota did not stop the task %s %v", blockedState, err)
	}
	request("DELETE", "/v1/projects/"+project+"/members/"+secondUser, nil, 200)
	token = secondToken
	request("GET", "/v1/runs/"+receipt.RunID, nil, 404)
	request("DELETE", "/v1/me/token", nil, 200)
	request("GET", "/v1/tasks/"+secondReceipt.TaskID, nil, 401)
	thirdToken := strings.Repeat("n", 40)
	thirdDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(thirdToken)))
	thirdUser, err := (postgres.Team{DB: db}).Enroll(ctx, project, user, "third-fixture-member", "developer", 2, thirdDigest)
	if err != nil || thirdUser == "" {
		t.Fatalf("central enrollment failed %v", err)
	}
	if _, err := (postgres.Team{DB: db}).Enroll(ctx, project, secondUser, "forbidden-member", "project_lead", 100, strings.Repeat("d", 64)); err == nil {
		t.Fatal("unauthorized enrollment succeeded")
	}
	token = thirdToken
	request("GET", "/v1/runs/"+receipt.RunID, nil, 200)
}

type fixtureGitHub struct {
	base    string
	branch  string
	pr      bool
	changed bool
}

func (f *fixtureGitHub) Call(_ context.Context, method, path string, input, output any) error {
	var response any
	switch {
	case strings.Contains(path, "/commits/main"):
		response = map[string]any{"sha": f.base, "commit": map[string]any{"tree": map[string]string{"sha": "base-tree"}}}
	case strings.HasSuffix(path, "/git/trees"):
		response = map[string]string{"sha": "candidate-tree"}
	case strings.HasSuffix(path, "/git/commits"):
		response = map[string]string{"sha": "candidate-commit"}
	case strings.Contains(path, "/git/matching-refs/"):
		response = []any{}
		if f.branch != "" {
			response = []any{map[string]any{"ref": f.branch, "object": map[string]string{"sha": "candidate-commit"}}}
		}
	case strings.HasSuffix(path, "/git/refs"):
		values := input.(map[string]string)
		f.branch = values["ref"]
	case method == "GET" && strings.Contains(path, "/pulls?"):
		response = []any{}
		if f.pr {
			response = []any{map[string]any{"html_url": "https://github.com/test/fixture-repo/pull/1", "draft": true, "head": map[string]string{"sha": "candidate-commit"}}}
		}
	case method == "GET" && strings.Contains(path, "/pulls/"):
		head := "candidate-commit"
		if f.changed {
			head = "changed-head"
		}
		response = map[string]any{"state": "open", "merged": false, "head": map[string]string{"sha": head}}
	case method == "POST" && strings.HasSuffix(path, "/pulls"):
		f.pr = true
		return fmt.Errorf("simulated lost PR response")
	default:
		return fmt.Errorf("unexpected GitHub call %s %s", method, path)
	}
	if output != nil {
		data, err := json.Marshal(response)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, output)
	}
	return nil
}
