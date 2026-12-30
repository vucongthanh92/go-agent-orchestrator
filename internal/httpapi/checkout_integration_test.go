package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

// recordingReader stands in for GitHub; the adapter has its own offline tests.
type recordingReader struct {
	token   string
	request checkout.Request
	during  func()
}

func (r *recordingReader) Checkout(_ context.Context, token string, request checkout.Request) (checkout.Workspace, error) {
	r.token, r.request = token, request
	if r.during != nil {
		r.during()
	}
	return checkout.Workspace{CommitSHA: request.CommitSHA}, nil
}

func TestTrustedCheckout(t *testing.T) {
	dsn := os.Getenv("CHECKOUT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires empty migrated agent_orchestrator_test_checkout_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_checkout_") {
		t.Fatal("unexpected schema")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	vault, err := auth.NewVault(bytes.Repeat([]byte{96}, 32))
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
		_, err = store.LinkRepository(ctx, user, name+"-link", project, gh.PublicRepository{ID: repository, FullName: "fixture/" + name, HTMLURL: "https://github.com/fixture/" + name, DefaultBranch: "main"}, 0)
		must(err)
		return project
	}
	alpha, beta := newProject("alpha", 701), newProject("beta", 702)
	sha := strings.Repeat("a", 40)
	accept := func(key, fixture string) string {
		t.Helper()
		receipt, err := (postgres.Tasks{DB: db, TeamAccess: true}).Create(ctx, alpha, user, key, task.Intake{Title: "Fixture", Description: "Synthetic", BaseSHA: sha, FixtureID: fixture})
		must(err)
		return receipt.RunID
	}
	reader := &recordingReader{}
	service := checkout.Service{Store: store, GitHub: reader}
	refused := func(name, project, run string, want error) {
		t.Helper()
		reader.token = ""
		if _, err := service.Run(ctx, project, run); !errors.Is(err, want) {
			t.Fatalf("%s: got %v want %v", name, err, want)
		}
		if reader.token != "" {
			t.Fatalf("%s: source was requested", name)
		}
	}

	refused("no profile", alpha, accept("handoff", ""), checkout.ErrNotReady)
	settings := execution.Default()
	settings.Limits.MaxFiles = 12
	must(store.SaveExecutionProfile(ctx, alpha, user, "profile", 1, settings))
	run := accept("bound", "")
	workspace, err := service.Run(ctx, alpha, run)
	must(err)
	if workspace.CommitSHA != sha || reader.token != "offline-owner-token" || reader.request != (checkout.Request{RepositoryID: 701, Branch: "main", CommitSHA: sha, MaxFiles: 12, MaxBytes: 8 << 20}) {
		t.Fatalf("unexpected request %+v", reader.request)
	}
	refused("fixture task", alpha, accept("fixture", "duplicate-credit-v1"), checkout.ErrNotReady)
	refused("other project", beta, run, checkout.ErrNotReady)

	// A read App binding never falls back to the owner's sign-in.
	must(db.Exec("UPDATE github_project_bindings SET read_installation_id=91 WHERE project_id=?", alpha).Error)
	refused("no read App", alpha, run, checkout.ErrAccess)
	must(db.Exec("UPDATE github_project_bindings SET read_installation_id=0 WHERE project_id=?", alpha).Error)

	// Role and cancellation are read again for each checkout and after it.
	setRole := func(role string) {
		must(db.Exec("UPDATE project_members SET role=? WHERE project_id=? AND user_id=?", role, alpha, user).Error)
	}
	setRole("viewer")
	refused("role removed", alpha, run, postgres.ErrForbidden)
	setRole("project_lead")
	reader.during = func() { setRole("viewer") }
	if _, err := service.Run(ctx, alpha, run); !errors.Is(err, postgres.ErrForbidden) {
		t.Fatal("role removed during download", err)
	}
	reader.during = nil
	setRole("project_lead")
	cancelled := accept("cancelled", "")
	must(db.Exec("UPDATE runs SET cancel_requested_at=now() WHERE id=?", cancelled).Error)
	refused("cancelled", alpha, cancelled, checkout.ErrNotReady)

	sourceBinding, err := store.CheckoutSource(ctx, alpha, run)
	must(err)
	profile, err := execution.New(701, "main", settings)
	must(err)
	rawProfile, err := json.Marshal(profile)
	must(err)
	hash := sha256.Sum256(rawProfile)
	profileDigest := hex.EncodeToString(hash[:])
	planDigest, bundleDigest := strings.Repeat("d", 64), strings.Repeat("e", 64)
	wantApproved := func(project, profileHash, planHash, bundleHash string, expected error) {
		t.Helper()
		if err := store.CheckBaseApprovals(ctx, project, run, sha, sourceBinding.PolicyDigest, profileHash, planHash, bundleHash); !errors.Is(err, expected) {
			t.Fatalf("approval guard: got %v want %v", err, expected)
		}
	}
	must(db.Exec("UPDATE runs SET state='WAITING_PLAN_APPROVAL',plan_digest=? WHERE id=?", planDigest, run).Error)
	wantApproved(alpha, profileDigest, planDigest, bundleDigest, checkout.ErrNotReady)
	approve := func(kind string) {
		t.Helper()
		tasks := postgres.Tasks{DB: db, TeamAccess: true}
		state, err := tasks.RunStatus(ctx, alpha, user, run)
		must(err)
		_, err = tasks.Approve(ctx, alpha, user, run, task.Approval{Kind: kind, Decision: "approved", ExpectedVersion: state.StateVersion, PlanDigest: planDigest, TestsDigest: bundleDigest, PolicyDigest: sourceBinding.PolicyDigest, BaseSHA: sha})
		must(err)
	}
	approve("plan")
	must(db.Exec("UPDATE runs SET state='WAITING_TEST_APPROVAL',tests_digest=? WHERE id=?", bundleDigest, run).Error)
	wantApproved(alpha, profileDigest, planDigest, bundleDigest, checkout.ErrNotReady)
	approve("tests")
	wantApproved(alpha, profileDigest, planDigest, bundleDigest, nil)
	wantApproved(beta, profileDigest, planDigest, bundleDigest, checkout.ErrNotReady)
	wantApproved(alpha, strings.Repeat("f", 64), planDigest, bundleDigest, checkout.ErrNotReady)
	wantApproved(alpha, profileDigest, planDigest, strings.Repeat("f", 64), checkout.ErrNotReady)

	// A changed profile stops the old run; the next one uses the new limits.
	reader.during = func() {
		settings.Limits.MaxFiles = 13
		must(store.SaveExecutionProfile(ctx, alpha, user, "profile-2", 2, settings))
	}
	if _, err := service.Run(ctx, alpha, run); !errors.Is(err, checkout.ErrNotReady) {
		t.Fatal("policy changed during download", err)
	}
	reader.during = nil
	refused("old policy", alpha, run, checkout.ErrNotReady)
	if _, err := service.Run(ctx, alpha, accept("new-policy", "")); err != nil || reader.request.MaxFiles != 13 {
		t.Fatal("new policy not used", err)
	}
	must(db.Exec("UPDATE owner_github_credentials SET expires_at=clock_timestamp()-interval '1 minute' WHERE user_id=?", user).Error)
	refused("sign-in expired", alpha, accept("expired", ""), checkout.ErrAccess)
}
