//go:build darwin || linux

package postgres

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

func TestApplianceBudgetDispatch(t *testing.T) {
	dsn := os.Getenv("APPLIANCE_DISPATCH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated agent_orchestrator_test_appliance_dispatch_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var schema string
	must(db.Raw("SELECT current_schema()").Row().Scan(&schema))
	if !strings.HasPrefix(schema, "agent_orchestrator_test_appliance_dispatch_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	const workerID = "fixture-appliance"
	must(db.Exec("UPDATE runs SET state='NEEDS_HUMAN'").Error)
	must(db.Exec("INSERT INTO project_members VALUES(?,?,'project_lead') ON CONFLICT DO NOTHING", project, owner).Error)
	team := Team{DB: db}
	setBudget := func(units int64) { t.Helper(); must(team.SetMember(ctx, project, owner, owner, "project_lead", units)) }
	setBudget(0)
	tasks := Tasks{DB: db, TeamAccess: true}
	sha := strings.Repeat("a", 40)
	create := func(key string) string {
		t.Helper()
		r, err := tasks.Create(ctx, project, owner, key, task.Intake{Title: "Offline fixture", Description: "Budgeted fixture", BaseSHA: sha, FixtureID: "duplicate-credit-v1"})
		must(err)
		return r.RunID
	}
	state := func(run string) task.RunStatus {
		t.Helper()
		result, err := tasks.RunStatus(ctx, project, owner, run)
		must(err)
		return result
	}
	value := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	approve := func(run, kind string) {
		t.Helper()
		current := state(run)
		_, err := tasks.Approve(ctx, project, owner, run, task.Approval{Kind: kind, Decision: "approved",
			ExpectedVersion: current.StateVersion, BaseSHA: sha, PlanDigest: value(current.PlanDigest), TestsDigest: value(current.TestsDigest), PolicyDigest: current.PolicyDigest})
		must(err)
	}
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	var real *sandbox.Manager
	if image != "" {
		binary, err := exec.LookPath("docker")
		must(err)
		real, err = sandbox.New(filepath.Join(t.TempDir(), "journal"), binary, image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
		must(err)
	}
	calls := 0
	verifier := func(ctx context.Context, job, source string) (workflow.LiveCheck, error) {
		calls++
		var started int64
		must(db.Table("steps").Where("operation_key=? AND status='STARTED'", job).Count(&started).Error)
		usage, err := team.Usage(ctx, project, owner)
		must(err)
		if usage.ReservedUnits != 1 || started != 1 {
			t.Fatalf("reservation or durable intent missing before sandbox: %+v/%d", usage, started)
		}
		if real != nil {
			return (workflow.SandboxVerifier{Manager: real, JobID: job}).Check(ctx, "fixture", source)
		}
		return workflow.LiveCheck{Stopped: true, Regression: source == workflow.FixtureBaseSource(), Passed: source != workflow.FixtureBaseSource()}, nil
	}
	dispatch := ApplianceDispatch{DB: db, WorkerID: workerID, Image: image, Verifier: verifier}
	leases := Leases{DB: db, EnforceQuota: true, ApplianceFixtureOnly: true}
	w := worker.Worker{Store: leases, ID: workerID, LeaseSeconds: 30, Heartbeat: 10 * time.Second}
	step := func(expected bool) {
		t.Helper()
		found, err := w.RunOnce(ctx, dispatch.Execute)
		must(err)
		if found != expected {
			t.Fatalf("claim=%v want %v", found, expected)
		}
	}
	regular, err := tasks.Create(ctx, project, owner, "unsupported", task.Intake{Title: "Repository task", Description: "Leave for human", BaseSHA: sha})
	must(err)
	step(false)
	if state(regular.RunID).State != "NEEDS_HUMAN" || calls != 0 {
		t.Fatal("unsupported real task escaped handoff")
	}
	usageBefore, err := team.Usage(ctx, project, owner)
	must(err)
	if usageBefore.UsedUnits != 0 || usageBefore.ReservedUnits != 0 {
		t.Fatal("unsupported handoff charged budget", usageBefore)
	}

	denied := create("denied")
	step(false)
	if value(state(denied).StopReason) != "QUOTA_OR_MEMBERSHIP_BLOCKED" || calls != 0 {
		t.Fatal("zero budget allowed dispatch")
	}
	setBudget(3)
	allowed := create("approved")
	step(true)
	approve(allowed, "plan")
	step(true)
	approve(allowed, "tests")
	step(true)
	if r := state(allowed); r.State != "NEEDS_HUMAN" || value(r.StopReason) != "OFFLINE_RUNNER_VERIFIED" || calls != 2 {
		t.Fatalf("unexpected offline result %+v, calls=%d", r, calls)
	}
	usage, err := team.Usage(ctx, project, owner)
	must(err)
	if usage.UsedUnits != 3 || usage.ReservedUnits != 0 {
		t.Fatal("incorrect settlement", usage)
	}
	exhausted := create("exhausted")
	step(false)
	if value(state(exhausted).StopReason) != "QUOTA_OR_MEMBERSHIP_BLOCKED" || calls != 2 {
		t.Fatal("exhausted budget allowed dispatch")
	}

	setBudget(5)
	interrupted := create("interrupted")
	step(true)
	approve(interrupted, "plan")
	claim, found, err := leases.Claim(ctx, workerID, 30)
	must(err)
	if !found || claim.ID != interrupted {
		t.Fatal("expected interrupted base claim")
	}
	job := "appliance-base-" + interrupted
	ok, err := dispatch.reserveSubmission(ctx, claim, "appliance_base", job, true)
	must(err)
	if !ok {
		t.Fatal("fixture could not persist submission intent")
	}
	if _, err := dispatch.reserveSubmission(ctx, claim, "appliance_base", job, true); !errors.Is(err, worker.ErrTerminationUnconfirmed) {
		t.Fatal("submission intent replay accepted", err)
	}
	must(db.Exec("UPDATE runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?", interrupted).Error)
	restartedDB, closeRestarted, err := Open(ctx, dsn)
	must(err)
	defer closeRestarted()
	restarted := Leases{DB: restartedDB, EnforceQuota: true, ApplianceFixtureOnly: true}
	n, err := restarted.QuarantineExpired(ctx)
	must(err)
	if n != 1 {
		t.Fatalf("expected one fenced attempt, got %d", n)
	}
	w.Store = restarted
	step(false)
	if r := state(interrupted); r.State != "NEEDS_HUMAN" || value(r.StopReason) != "TERMINATION_UNCONFIRMED" || calls != 2 {
		t.Fatalf("crash replayed or stop treated as confirmed %+v calls=%d", r, calls)
	}
	usage, err = team.Usage(ctx, project, owner)
	must(err)
	if usage.UsedUnits != 4 || usage.ReservedUnits != 1 {
		t.Fatal("ambiguous attempt released or charged twice", usage)
	}
}
