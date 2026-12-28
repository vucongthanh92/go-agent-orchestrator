package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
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
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func TestWorkspaceArchiveRestore(t *testing.T) {
	dsn := os.Getenv("WORKSPACE_LIFECYCLE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_lifecycle_* schema")
	}
	db, closeDB, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_lifecycle_") {
		t.Fatal("unexpected schema")
	}
	ctx := t.Context()
	const user = "00000000-0000-0000-0000-000000000002"
	const org = "00000000-0000-0000-0000-000000000001"
	const project = "00000000-0000-0000-0000-000000000003"
	const run = "00000000-0000-0000-0000-000000000006"
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	denySQL := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err == nil {
			t.Fatal("archived write bypassed database guard")
		}
	}
	exec("INSERT INTO organization_members(org_id,user_id,role) VALUES(?,?,'admin')", org, user)
	exec("INSERT INTO project_members VALUES(?,?,'project_lead')", project, user)
	exec("INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES(?,?,1000)", project, user)
	exec("INSERT INTO github_project_bindings(project_id,org_id,repository_id) VALUES(?,?,701)", project, org)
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
	session, err := store.Finish(ctx, flow, gh.LoginGrant{Identity: gh.Identity{ID: 123, Login: "fixture-owner"}, Token: "synthetic-lifecycle-token"})
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://127.0.0.1:8080"
	provider := &offlineGitHub{verifiers: map[string]bool{}}
	handler, err := NewGitHubUI(db, GitHubUIConfig{Local: LocalUIConfig{Origin: origin}, Callback: origin + callbackPath, Vault: vault, Login: gh.OAuth{Transport: provider}})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, key, csrf, requestOrigin string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if cookie {
			r.AddCookie(&http.Cookie{Name: ownerCookie, Value: session.Token})
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Origin", requestOrigin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	code := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("HTTP %d want %d: %s", w.Code, want, w.Body.String())
		}
	}
	action := func(kind, id, verb, name, key string, version int64) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"confirm_name": name, "expected_version": version})
		return request("POST", "/v1/ui/workspace/"+kind+"/"+id+"/"+verb, string(raw), key, session.CSRF, origin, true)
	}
	view := func(kind, id string) postgres.LifecycleView {
		t.Helper()
		w := request("GET", "/v1/ui/workspace/"+kind+"/"+id+"/lifecycle", "", "", "", "", true)
		code(w, 200)
		var v postgres.LifecycleView
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	projectName := "https://example.invalid/repo"
	path := "/v1/ui/workspace/projects/" + project + "/archive"
	body := fmt.Sprintf(`{"confirm_name":%q,"expected_version":0}`, projectName)
	code(request("POST", path, body, "no-session", session.CSRF, origin, false), 401)
	code(request("POST", path, body, "csrf", "bad", origin, true), 403)
	code(request("POST", path, body, "origin", session.CSRF, "https://evil.invalid", true), 403)
	code(action("projects", project, "archive", "wrong", "wrong", 0), 409)
	if len(view("projects", project).Blockers) == 0 {
		t.Fatal("queued runs not reported")
	}
	code(action("projects", project, "archive", projectName, "blocked", 0), 409)

	// Real queue claim races with archive; no runtime is spawned by this fixture.
	var claimErr, earlyArchiveErr error
	var claimed worker.Claim
	var found bool
	var claimRace sync.WaitGroup
	claimRace.Add(2)
	go func() {
		defer claimRace.Done()
		claimed, found, claimErr = (postgres.Leases{DB: db}).Claim(ctx, "synthetic-claim-worker", 60)
	}()
	go func() {
		defer claimRace.Done()
		_, earlyArchiveErr = store.ChangeLifecycle(ctx, user, "claim-race", "project", project, "archive", projectName, 0)
	}()
	claimRace.Wait()
	if claimErr != nil || !errors.Is(earlyArchiveErr, postgres.ErrLifecycleConflict) {
		t.Fatal("claim/archive race violated run blocker")
	}
	for _, id := range []string{run, "00000000-0000-0000-0000-000000000007"} {
		if _, err := (postgres.Tasks{DB: db, TeamAccess: true}).CancelRun(ctx, project, user, id); err != nil {
			t.Fatal(err)
		}
	}

	if found {
		ok, err := (postgres.Leases{DB: db}).ConfirmCancelled(ctx, "synthetic-claim-worker", claimed)
		if err != nil || !ok {
			t.Fatal("synthetic idle claim cancellation not confirmed")
		}
	}
	// An expired lease is still ownership, not proof of stopped execution.
	exec("UPDATE runs SET state='NEEDS_HUMAN',cancelled_at=NULL,worker_id='synthetic-worker',lease_until=clock_timestamp()-interval '1 hour',stop_reason='TERMINATION_UNCONFIRMED' WHERE id=?", run)
	code(action("projects", project, "archive", projectName, "unknown-stop", 0), 409)
	exec("UPDATE runs SET state='FAILED',worker_id=NULL,lease_until=NULL WHERE id=?", run)
	code(action("projects", project, "archive", projectName, "lost-stop-marker", 0), 409)
	exec("UPDATE runs SET stop_reason=NULL WHERE id=?", run)
	exec("INSERT INTO live_operations(run_id,operation_key,kind,fence_token,status) VALUES(?,'synthetic-stop-fixture','model',0,'QUARANTINED')", run)
	code(action("projects", project, "archive", projectName, "live-unknown", 0), 409)
	exec("UPDATE live_operations SET status='STOPPED',ended_at=clock_timestamp() WHERE run_id=?", run)
	exec("INSERT INTO steps(id,run_id,role,stage,attempt,status,operation_key,started_at) VALUES(gen_random_uuid(),?,'developer','fixture',1,'RUNNING','synthetic-legacy-step',clock_timestamp())", run)
	code(action("projects", project, "archive", projectName, "step-unknown", 0), 409)
	exec("UPDATE steps SET status='FAILED',ended_at=clock_timestamp() WHERE run_id=?", run)
	reservation, err := (postgres.Team{DB: db}).Reserve(ctx, project, user, "archive-fixture", 1)
	if err != nil {
		t.Fatal(err)
	}
	code(action("projects", project, "archive", projectName, "quota", 0), 409)
	if err := (postgres.Team{DB: db}).Settle(ctx, project, user, reservation.ID, 1); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE runs SET state='MERGED' WHERE id=?", run)
	exec("INSERT INTO publication_operations(run_id,repository,branch,base_sha,candidate_sha) VALUES(?,'fixture/repo','synthetic/archive','base','candidate')", run)
	code(action("projects", project, "archive", projectName, "publication", 0), 409)
	exec("UPDATE publication_operations SET pr_url='https://github.com/fixture/repo/pull/1' WHERE run_id=?", run)
	source := incomingSource("github")
	source.ProjectID = project
	source.OwnerID = user
	if err := (postgres.Incoming{DB: db}).RegisterSource(ctx, source); err != nil {
		t.Fatal(err)
	}
	pair, err := (postgres.LocalUI{DB: db}).IssuePairCode(ctx, project, user)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := (postgres.LocalUI{DB: db}).Pair(ctx, pair.Code)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Activate(ctx, session.Token, project); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		parts := []string{}
		for _, table := range []string{"tasks", "runs", "steps", "live_operations", "publication_operations", "policy_versions", "approvals", "audit_events", "checks", "artifacts", "run_verifications", "live_workflows", "quota_accounts", "quota_reservations"} {
			var raw string
			if err := db.Raw("SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text FROM " + table + " t").Row().Scan(&raw); err != nil {
				t.Fatal(err)
			}
			parts = append(parts, raw)
		}
		return strings.Join(parts, "\n")
	}
	historyBefore := snapshot()
	code(action("organizations", org, "archive", "test", "org-before-child", 0), 409)

	exec(`CREATE FUNCTION reject_lifecycle_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic audit failure'; END $$`)
	exec("CREATE TRIGGER reject_lifecycle_audit BEFORE INSERT ON workspace_lifecycle_changes FOR EACH ROW EXECUTE FUNCTION reject_lifecycle_audit()")
	code(action("projects", project, "archive", projectName, "archive-project", 0), 503)
	if _, err := (postgres.LocalUI{DB: db}).Session(ctx, paired.Token); err != nil {
		t.Fatal("failed audit revoked pairing")
	}
	active, err := store.Session(ctx, session.Token)
	if err != nil || active.ActiveProjectID == nil {
		t.Fatal("failed audit cleared active selection")
	}
	var stillEnabled bool
	if err := db.Table("incoming_sources").Select("enabled").Where("id=?", source.ID).Row().Scan(&stillEnabled); err != nil || !stillEnabled {
		t.Fatal("failed audit disabled source")
	}
	exec("DROP TRIGGER reject_lifecycle_audit ON workspace_lifecycle_changes")
	exec("DROP FUNCTION reject_lifecycle_audit()")
	// Concurrent duplicate archive has one audit and stable replay receipt.
	var wg sync.WaitGroup
	out := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out <- action("projects", project, "archive", projectName, "archive-project", 0)
		}()
	}
	wg.Wait()
	first, second := <-out, <-out
	code(first, 200)
	code(second, 200)
	if !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatal("lifecycle replay differs")
	}
	var row struct {
		Enabled          bool
		ArchiveEnabled   *bool
		ArchivedAt       *string
		LifecycleVersion int64
	}
	if err := db.Table("projects").Where("id=?", project).Take(&row).Error; err != nil || row.Enabled || row.ArchiveEnabled == nil || !*row.ArchiveEnabled || row.LifecycleVersion != 1 {
		t.Fatal("archive did not preserve enabled state")
	}
	var enabled bool
	if err := db.Table("incoming_sources").Select("enabled").Where("id=?", source.ID).Row().Scan(&enabled); err != nil || enabled {
		t.Fatal("source not paused")
	}
	current, err := store.Session(ctx, session.Token)
	if err != nil || current.ActiveProjectID != nil {
		t.Fatal("active project was not cleared")
	}
	if _, err := (postgres.LocalUI{DB: db}).Session(ctx, paired.Token); err == nil {
		t.Fatal("old pairing survived archive")
	}
	if err := store.Activate(ctx, session.Token, project); err == nil {
		t.Fatal("archived project selected")
	}
	code(request("GET", "/v1/ui/workspace/projects/"+project+"/history", "", "", "", "", true), 200)
	if _, err := (postgres.Tasks{DB: db}).Create(ctx, project, user, "archived-intake", task.Intake{BaseSHA: strings.Repeat("b", 40)}); err == nil {
		t.Fatal("development intake accepted archive")
	}
	denySQL("UPDATE runs SET state='QUEUED',cancelled_at=NULL WHERE id=?", run)
	denySQL("UPDATE projects SET enabled=true WHERE id=?", project)
	denySQL("INSERT INTO tasks(id,project_id,owner_id,source,request_key,request_digest,source_revision,issue_snapshot_ref) VALUES(gen_random_uuid(),?,?,'manual','bypass','digest','rev','snapshot')", project, user)
	denySQL("INSERT INTO live_operations(run_id,operation_key,kind,fence_token,status) VALUES(?,'bypass','model',0,'STARTED')", run)
	if _, found, err := (postgres.Leases{DB: db}).Claim(ctx, "archived-worker", 30); err != nil || found {
		t.Fatal("archived worker claim succeeded")
	}
	if err := (postgres.Incoming{DB: db}).Receive(ctx, source.ID, "after-archive", inbox.Digest([]byte("synthetic")), nil); err == nil {
		t.Fatal("archived ingress accepted delivery")
	}
	code(action("organizations", org, "archive", "test", "archive-org", 0), 200)
	code(request("GET", "/v1/ui/workspace/projects/"+project+"/history", "", "", "", "", true), 200)
	code(action("projects", project, "restore", projectName, "parent-block", 1), 409)
	denySQL("INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES(gen_random_uuid(),?,'pending','bypass','','')", org)
	code(action("organizations", org, "restore", "test", "restore-org", 1), 200)
	code(action("projects", project, "restore", projectName, "restore-project", 1), 200)
	code(action("projects", project, "restore", projectName, "restore-project", 1), 200)
	if after := snapshot(); after != historyBefore {
		t.Fatal("archive/restore mutated history, evidence, quota or policy")
	}
	if err := db.Table("incoming_sources").Select("enabled").Where("id=?", source.ID).Row().Scan(&enabled); err != nil || enabled {
		t.Fatal("restore reactivated source")
	}
	if _, err := (postgres.LocalUI{DB: db}).Session(ctx, paired.Token); err == nil {
		t.Fatal("restore revived revoked pairing")
	}
	if err := store.Activate(ctx, session.Token, project); err != nil {
		t.Fatal(err)
	}
	// Replays must still require current permissions.
	exec("UPDATE project_members SET role='viewer' WHERE project_id=? AND user_id=?", project, user)
	code(action("projects", project, "archive", projectName, "archive-project", 0), 403)
	exec("UPDATE project_members SET role='project_lead' WHERE project_id=? AND user_id=?", project, user)

	exec("UPDATE organization_members SET role='member' WHERE org_id=? AND user_id=?", org, user)
	code(action("organizations", org, "archive", "test", "archive-org", 0), 403)
	exec("UPDATE organization_members SET role='admin' WHERE org_id=? AND user_id=?", org, user)
	exec("INSERT INTO organizations(id,name) VALUES('00000000-0000-0000-0000-000000000082','Other')")
	code(action("organizations", "00000000-0000-0000-0000-000000000082", "archive", "Other", "foreign", 0), 403)
	// A disabled, unlinked draft remains disabled after restore.
	draft, err := store.CreateProject(ctx, user, "draft", org, "Draft")
	if err != nil {
		t.Fatal(err)
	}
	code(action("projects", draft, "archive", "Draft", "archive-draft", 0), 200)
	code(action("projects", draft, "restore", "Draft", "restore-draft", 1), 200)
	if err := db.Table("projects").Select("enabled").Where("id=?", draft).Row().Scan(&enabled); err != nil || enabled {
		t.Fatal("restore enabled an unlinked draft")
	}
	// Archive and intake share the project lock: they cannot both succeed.
	var archiveErr, intakeErr error
	var created task.Receipt
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, archiveErr = store.ChangeLifecycle(ctx, user, "race-archive", "project", project, "archive", projectName, 2)
	}()
	go func() {
		defer wg.Done()
		created, intakeErr = (postgres.Tasks{DB: db, TeamAccess: true}).Create(ctx, project, user, "race-intake", task.Intake{BaseSHA: strings.Repeat("c", 40)})
	}()
	wg.Wait()
	if archiveErr == nil && intakeErr == nil {
		t.Fatal("archive/intake race admitted queued work into archive")
	}
	if intakeErr == nil {
		if created.RunID == "" || !errors.Is(archiveErr, postgres.ErrLifecycleConflict) {
			t.Fatal("unexpected intake winner")
		}
	}
	if archiveErr != nil && intakeErr != nil {
		t.Fatalf("race had no winner: %v %v", archiveErr, intakeErr)
	}
	if provider.exchanges != 0 {
		t.Fatal("archive invoked provider")
	}
}
