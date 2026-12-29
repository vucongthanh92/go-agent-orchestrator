package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/orchestration"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/opencode"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/routing"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

func TestDurableLiveCancellation(t *testing.T) { runFullFlow(t, false, true, true) }
func TestDurableAssignedRoleSwap(t *testing.T) { runFullFlow(t, false, true, false, true, true) }
func TestDurableAssignedChangedAssignment(t *testing.T) {
	runFullFlow(t, false, true, false, true, false, true)
}
func TestDurableAssignedFullFlow(t *testing.T) { runFullFlow(t, false, true, false, true) }
func TestDurableLiveFullFlow(t *testing.T)     { runFullFlow(t, false, true) }
func runFullFlow(t *testing.T, tamper bool, liveOption ...bool) {
	swapRoles := len(liveOption) > 3 && liveOption[3]
	tamperAssignment := len(liveOption) > 4 && liveOption[4]
	assignedMode := len(liveOption) > 2 && liveOption[2]
	cancelMode := len(liveOption) > 1 && liveOption[1]
	started := make(chan string, 1)
	notify := func(id string) error {
		select {
		case started <- id:
		default:
		}
		return nil
	}
	liveMode := len(liveOption) > 0 && liveOption[0]
	if liveMode && os.Getenv("FULLFLOW_GITHUB_REPO") != "" {
		t.Fatal("live model acceptance does not authorize real publication")
	}

	dsn := os.Getenv("FULLFLOW_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires agent_orchestrator_test_fullflow_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeDB() })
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
	var livePipeline postgres.LivePipeline
	if liveMode {
		if err := db.Exec(`UPDATE policy_versions SET config_json='{"enabled_profiles":["codex-primary","gemini-assistant"]}' WHERE project_id=?`, project).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if t.Failed() {
				var rows []struct{ OperationKey, Status, OutputText string }
				db.Table("live_operations").Select("operation_key,status,output_text").Scan(&rows)
				for _, row := range rows {
					if len(row.OutputText) > 1200 {
						row.OutputText = row.OutputText[:1200]
					}
					t.Logf("synthetic operation %+v", row)
				}
			}
		})
		image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
		if image == "" {
			t.Skip("explicit digest-pinned verifier image required")
		}
		docker, err := exec.LookPath("docker")
		if err != nil {
			t.Fatal(err)
		}
		m, err := sandbox.New(filepath.Join(t.TempDir(), "runners"), docker, image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		var generator agent.Generator = liveFixtureGenerator{}
		if cancelMode {
			generator = cancelLiveGenerator{started: started}
		}
		if binary := os.Getenv("OPENCODE_LIVE_TEST_BINARY"); binary != "" {
			home := os.Getenv("OPENCODE_LIVE_TEST_HOME")
			if home == "" {
				t.Fatal("credential HOME opt-in missing")
			}
			generator = observedGenerator{inner: opencode.Generator{Binary: binary, CredentialHome: home, Timeout: 90 * time.Second, OnSession: func(id string) error {
				if cancelMode {
					return notify(id)
				}
				return nil
			}}, report: func(g agent.Generation, err error) {
				if err != nil {
					t.Logf("synthetic adapter stopped=%t session=%s error=%v", g.Stopped, g.SessionID, err)
				}
			}}
		}
		primary, assistant := workflow.LiveProfiles()
		if model := os.Getenv("OPENCODE_LIVE_TEST_GEMINI_MODEL"); model != "" {
			assistant.Model.ID = model
		}
		livePipeline = postgres.LivePipeline{DB: db, Workflow: workflow.LiveFixture{Generator: generator, Primary: primary, Assistant: assistant, VerifierImage: image, ConfigDigest: workflow.LiveConfigurationFor(image, primary, assistant)}, Verifier: func(o workflow.VerificationObserver) workflow.LiveVerifier {
			return workflow.SandboxVerifier{Manager: m, Observer: o}
		}}
	}
	var assignments []agent.RoleAssignment
	if assignedMode {
		dir := t.TempDir()
		helper := filepath.Join(dir, "cli-fixture")
		linuxHelper := filepath.Join(dir, "cli-fixture-linux")
		build := func(output string, linux bool) {
			t.Helper()
			cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", output, "github.com/vucongthanh92/go-agent-orchestrator/cmd/cli-fixture")
			if linux {
				arch, err := exec.Command("docker", "image", "inspect", os.Getenv("GAO_VERIFIER_TEST_IMAGE"), "--format", "{{.Architecture}}").Output()
				if err != nil {
					t.Fatal(err)
				}
				cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+strings.TrimSpace(string(arch)), "CGO_ENABLED=0")
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("build fixture: %v %s", err, out)
			}
		}
		build(helper, false)
		build(linuxHelper, true)
		raw, err := os.ReadFile("../../configs/task-roles.example.json")
		if err != nil {
			t.Fatal(err)
		}
		var plan agent.TaskPlan
		if json.Unmarshal(raw, &plan) != nil {
			t.Fatal("bad assignment fixture")
		}
		assignments = plan.Assignments
		for i := range assignments {
			if assignments[i].Agent != nil {
				assignments[i].Agent.Model.ID = "fixture-model"
			}
		}
		model := func(runtime, provider string) routing.Binding {
			return routing.Binding{Runtime: runtime, Model: agent.Model{ProviderID: provider, ID: "fixture-model"}}
		}
		config := orchestration.AssignedConfig{OfflineFixtureBinary: helper, Profiles: []routing.Profile{
			{ID: "claude-primary", Name: "Planning Lead", Mode: "primary", Priority: 100, Roles: []string{"planner", "reviewer", "developer", "publication_author"}, Permissions: []string{"generate_text", "develop_in_sandbox"}, Providers: []routing.Binding{model("claude", "anthropic")}},
			{ID: "codex-primary", Name: "Development Lead", Mode: "primary", Priority: 100, Roles: []string{"planner", "reviewer", "developer", "test_author", "publication_author"}, Permissions: []string{"generate_text", "delegate", "develop_in_sandbox"}, Providers: []routing.Binding{model("codex", "openai")}},
			{ID: "gemini-assistant", Name: "Test Author", Mode: "subagent", Priority: 50, Roles: []string{"test_author"}, Permissions: []string{"generate_text"}, Providers: []routing.Binding{model("gemini", "google")}},
		}, Runtimes: map[string]orchestration.NativeConfig{"claude": {Version: "fixture-only"}, "codex": {Version: "fixture-only"}, "gemini": {Version: "fixture-only"}}, Developers: map[string]orchestration.DeveloperConfig{"codex": {Version: "offline-cli-runtime-v1", Files: map[string]string{"cli-fixture": linuxHelper}, Argv: []string{"/bin/sh", "-c", "chmod 700 /workspace/cli-fixture && /workspace/cli-fixture --developer < /workspace/task-prompt.txt"}}}}
		config.Developers["claude"] = config.Developers["codex"]
		if swapRoles {
			for i := range assignments {
				a := assignments[i].Agent
				if a == nil {
					continue
				}
				switch assignments[i].Role {
				case agent.Planner, agent.Reviewer:
					a.ProfileID = "codex-primary"
					a.Runtime = "codex"
					a.Model.ProviderID = "openai"
				case agent.Developer, agent.PublicationAuthor:
					a.ProfileID = "claude-primary"
					a.Runtime = "claude"
					a.Model.ProviderID = "anthropic"
				}
			}
		}

		docker, err := exec.LookPath("docker")
		if err != nil {
			t.Fatal(err)
		}
		factory, manager, err := orchestration.BuildAssigned(config, filepath.Join(dir, "state"), docker, os.Getenv("GAO_VERIFIER_TEST_IMAGE"))
		if err != nil {
			t.Fatal(err)
		}
		livePipeline = postgres.LivePipeline{DB: db, Assigned: factory, Verifier: func(o workflow.VerificationObserver) workflow.LiveVerifier {
			return workflow.SandboxVerifier{Manager: manager, Observer: o}
		}}
		if err := db.Exec(`UPDATE policy_versions SET config_json='{"enabled_profiles":["codex-primary","gemini-assistant","claude-primary"]}' WHERE project_id=?`, project).Error; err != nil {
			t.Fatal(err)
		}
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
	runtime := ""
	if liveMode {
		runtime = "opencode"
	}
	input := task.Intake{Runtime: runtime, FixtureID: "duplicate-credit-v1", Title: "Duplicate credit fixture", Description: "Synthetic approved fixture", BaseSHA: baseSHA}
	if assignedMode {
		input.Runtime = "assigned-cli"
		input.RoleAssignments = assignments
		input.AssignmentRevision = 1
	}
	response := request("POST", "/v1/projects/"+project+"/tasks", input, 202)
	if liveMode {
		replay := request("POST", "/v1/projects/"+project+"/tasks", input, 202)
		if !bytes.Equal(response.Body.Bytes(), replay.Body.Bytes()) {
			t.Fatal("live intake replay created a different run")
		}
	}
	var receipt task.Receipt
	if json.Unmarshal(response.Body.Bytes(), &receipt) != nil {
		t.Fatal("bad receipt")
	}
	dispatch := func(instance string) {
		t.Helper()
		w := worker.Worker{Store: postgres.Leases{DB: db, EnforceQuota: true}, ID: instance, LeaseSeconds: 30, Heartbeat: time.Second}
		step := (postgres.FixturePipeline{DB: db, WorkerID: instance}).Execute
		if liveMode {
			livePipeline.WorkerID = instance
			step = livePipeline.Execute
		}
		found, err := w.RunOnce(ctx, step)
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
	var cancelResponse chan int
	if cancelMode {
		cancelResponse = make(chan int, 1)
		go func() {
			select {
			case <-started:
			case <-ctx.Done():
				cancelResponse <- 0
				return
			}
			req := httptest.NewRequest("POST", "/v1/runs/"+receipt.RunID+"/cancel", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			cancelResponse <- w.Code
		}()
	}
	dispatch("planner")
	if cancelMode {
		if <-cancelResponse != 202 || status().State != "CANCELLED" {
			t.Fatal("active native session was not cancelled")
		}
		operations := request("GET", "/v1/runs/"+receipt.RunID+"/operations", nil, 200)
		var rows []task.RuntimeOperation
		if json.Unmarshal(operations.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].SessionID == nil || rows[0].Status != "FAILED" {
			t.Fatalf("cancel stop receipt missing: %s", operations.Body)
		}
		usage, err := (postgres.Team{DB: db}).Usage(ctx, project, user)
		if err != nil || usage.ReservedUnits != 0 || usage.UsedUnits != 1 {
			t.Fatal("cancel quota settlement", usage, err)
		}
		return
	}
	if tamperAssignment {
		changed := input
		changed.RoleAssignments = append([]agent.RoleAssignment(nil), input.RoleAssignments...)
		copyAgent := *changed.RoleAssignments[0].Agent
		copyAgent.Model.ID = "unapproved-model"
		changed.RoleAssignments[0].Agent = &copyAgent
		raw, _ := json.Marshal(changed)
		if err := db.Table("task_intake").Where("task_id=?", receipt.TaskID).Update("request_payload", string(raw)).Error; err != nil {
			t.Fatal(err)
		}
		var saved struct{ Bundle []byte }
		if err := db.Table("live_workflows").Where("run_id=?", receipt.RunID).Take(&saved).Error; err != nil {
			t.Fatal(err)
		}
		var bundle workflow.LiveBundle
		_ = json.Unmarshal(saved.Bundle, &bundle)
		current := status()
		var approval task.Approval
		approval.Kind = "plan"
		approval.Decision = "approved"
		approval.ExpectedVersion = current.StateVersion
		approval.PlanDigest = bundle.PlanDigest
		approval.BaseSHA = baseSHA
		approval.PolicyDigest = "fixture"
		request("POST", "/v1/runs/"+receipt.RunID+"/approvals", approval, 200)
		dispatch("changed-assignment")
		if status().State != "NEEDS_HUMAN" {
			t.Fatal("changed role was executed")
		}
		var count int64
		db.Table("live_operations").Where("run_id=? AND kind='model'", receipt.RunID).Count(&count)
		if count != 1 {
			t.Fatal("changed role submitted another model operation")
		}
		return
	}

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
	if liveMode {
		_, found, err := (postgres.Leases{DB: db, EnforceQuota: true}).Claim(ctx, "before-test-approval", 30)
		if err != nil || found {
			t.Fatal("implementation bypassed test approval", err)
		}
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
	if liveMode {
		operations := request("GET", "/v1/runs/"+receipt.RunID+"/operations", nil, 200)
		var rows []map[string]any
		if json.Unmarshal(operations.Body.Bytes(), &rows) != nil || len(rows) < 6 {
			t.Fatalf("missing live operation ledger: %s", operations.Body)
		}
		sessions := map[string]bool{}
		for _, row := range rows {
			if row["kind"] == "model" {
				profile, ok := row["profile"].(map[string]any)
				if !ok {
					t.Fatal("model profile is not structured JSON", row)
				}
				want := float64(100)
				if profile["id"] == "gemini-assistant" {
					want = 50
				}
				if profile["priority"] != want {
					t.Fatal("wrong profile priority", profile)
				}
				if os.Getenv("OPENCODE_LIVE_TEST_BINARY") != "" {
					id, ok := row["session_id"].(string)
					if !ok || id == "" || sessions[id] {
						t.Fatal("role session reused", row)
					}
					sessions[id] = true
				}
			}
			if row["status"] != "STOPPED" {
				t.Fatalf("unconfirmed operation %+v", row)
			}
		}
	}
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
	if liveMode {
		var saved workflow.LiveBundle
		if json.Unmarshal(evidence.Report, &saved) != nil {
			t.Fatal("bad live evidence")
		}
		if mock, ok := api.(*fixtureGitHub); ok && mock.tree["testdata/published/"+receipt.RunID+"/credit.go"] != saved.Candidate {
			t.Fatal("publisher did not use verified live snapshot")
		}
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
	for _, kind := range []string{"evidence", "artifacts", "events", "proposal", "operations"} {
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
	if assignedMode {
		request("PUT", "/v1/projects/"+project+"/members/"+secondUser, map[string]any{"role": "developer", "limit_units": 0}, 200)
		token = secondToken
		request("POST", "/v1/projects/"+project+"/tasks", input, 403)
		token = firstToken
		request("PUT", "/v1/projects/"+project+"/members/"+secondUser, map[string]any{"role": "viewer", "limit_units": 0}, 200)
	}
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
		var diagnostic []map[string]any
		db.Table("runs").Select("id,state,worker_id,project_id,stop_reason,fence_token,state_version,next_run_at,deadline_at,cancel_requested_at").Find(&diagnostic)
		t.Logf("synthetic dispatch state: %+v", diagnostic)
		var quota []map[string]any
		db.Table("quota_accounts").Select("project_id,user_id,limit_units,reserved_units,used_units").Find(&quota)
		t.Logf("synthetic quota state: %+v", quota)
		var locks []map[string]any
		db.Raw("SELECT locktype,mode,granted,count(*) AS count FROM pg_locks WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND locktype='advisory' GROUP BY locktype,mode,granted").Scan(&locks)
		t.Logf("database advisory lock counts (not proof of the earlier claim snapshot): %+v", locks)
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
	tree    map[string]string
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
		f.tree = map[string]string{}
		for _, entry := range input.(map[string]any)["tree"].([]map[string]string) {
			f.tree[entry["path"]] = entry["content"]
		}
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

type liveFixtureGenerator struct{}

func (liveFixtureGenerator) Generate(_ context.Context, _ agent.Profile, prompt string) (agent.Generation, error) {
	output := ""
	switch {
	case strings.Contains(prompt, `"role":"planner"`):
		output = `{"summary":"Deduplicate event IDs","scope":["credit.go"]}`
	case strings.Contains(prompt, `"role":"test_author"`):
		output = `{"summary":"Frozen duplicate and distinct assertions","assertions":["duplicate","distinct"]}`
	case strings.Contains(prompt, `"role":"developer"`):
		data, _ := json.Marshal(workflow.LiveCandidate{Source: "package credit\nfunc Total(ids []string) int { seen:=make(map[string]bool);for _,id:=range ids {seen[id]=true}; return 100*len(seen) }\n"})
		output = string(data)
	case strings.Contains(prompt, `"role":"reviewer"`):
		output = `{"verdict":"approved","findings":[]}`
	default:
		return agent.Generation{Stopped: true}, fmt.Errorf("unknown fixture role")
	}
	return agent.Generation{Stopped: true, SessionID: "synthetic", Text: output}, nil
}

type observedGenerator struct {
	inner  agent.Generator
	report func(agent.Generation, error)
}

func (g observedGenerator) Generate(ctx context.Context, p agent.Profile, prompt string) (agent.Generation, error) {
	out, err := g.inner.Generate(ctx, p, prompt)
	g.report(out, err)
	return out, err
}

func (g observedGenerator) GenerateObserved(ctx context.Context, p agent.Profile, prompt string, observer func(string) error) (agent.Generation, error) {
	if inner, ok := g.inner.(agent.SessionGenerator); ok {
		out, err := inner.GenerateObserved(ctx, p, prompt, observer)
		g.report(out, err)
		return out, err
	}
	return g.Generate(ctx, p, prompt)
}

type cancelLiveGenerator struct{ started chan string }

func (g cancelLiveGenerator) Generate(ctx context.Context, p agent.Profile, prompt string) (agent.Generation, error) {
	return g.GenerateObserved(ctx, p, prompt, nil)
}
func (g cancelLiveGenerator) GenerateObserved(ctx context.Context, _ agent.Profile, _ string, observer func(string) error) (agent.Generation, error) {
	id := "synthetic-cancel-session"
	if observer != nil {
		if err := observer(id); err != nil {
			return agent.Generation{Stopped: true}, err
		}
	}
	select {
	case g.started <- id:
	case <-ctx.Done():
	}
	<-ctx.Done()
	return agent.Generation{Stopped: true, SessionID: id}, ctx.Err()
}
