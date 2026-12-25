package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"os"
	"strings"
	"testing"
	"time"
)

type liveGenerateFunc func(context.Context, agent.Profile, string) (agent.Generation, error)

func (f liveGenerateFunc) Generate(ctx context.Context, p agent.Profile, s string) (agent.Generation, error) {
	return f(ctx, p, s)
}

type unusedLiveVerifier struct{}

func (unusedLiveVerifier) Check(context.Context, string, string) (workflow.LiveCheck, error) {
	return workflow.LiveCheck{Stopped: true}, errors.New("unexpected verifier")
}
func TestLivePipelineSafety(t *testing.T) {
	dsn := os.Getenv("LIVE_SAFETY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated live safety schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_live_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	for _, q := range []string{`UPDATE runs SET state='NEEDS_HUMAN'`, `INSERT INTO project_members VALUES('` + project + `','` + owner + `','project_lead')`, `INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES('` + project + `','` + owner + `',100)`, `UPDATE policy_versions SET config_json='{"enabled_profiles":["codex-primary","gemini-assistant"]}'`} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := Tasks{DB: db}
	leases := Leases{DB: db, EnforceQuota: true}
	makeRun := func(key string) task.Receipt {
		t.Helper()
		if err := db.Exec(`UPDATE runs SET state='NEEDS_HUMAN',worker_id=NULL,lease_until=NULL WHERE worker_id IS NOT NULL`).Error; err != nil {
			t.Fatal(err)
		}
		r, err := store.Create(ctx, project, owner, key, task.Intake{Runtime: "opencode", FixtureID: "duplicate-credit-v1", Title: "Synthetic", Description: "Synthetic", BaseSHA: strings.Repeat("a", 40)})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	primary, assistant := workflow.LiveProfiles()
	basePipeline := LivePipeline{DB: db, WorkerID: "live-test", Workflow: workflow.LiveFixture{ConfigDigest: "pinned-config", Primary: primary, Assistant: assistant}, Verifier: func(workflow.VerificationObserver) workflow.LiveVerifier { return unusedLiveVerifier{} }}
	t.Run("fence and call budget", func(t *testing.T) {
		r := makeRun("fence")
		claim, found, err := leases.Claim(ctx, "live-test", 30)
		if err != nil || !found || claim.ID != r.RunID {
			t.Fatal("claim", err)
		}
		s := liveSession{basePipeline, claim}
		for i := range 6 {
			if err := s.reserve(ctx, string(rune('a'+i)), primary, "input"); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.reserve(ctx, "seventh", primary, "input"); err == nil {
			t.Fatal("unbounded calls")
		}
		if err := db.Exec(`UPDATE runs SET fence_token=fence_token+1 WHERE id=?`, r.RunID).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.complete(ctx, "a", agent.Generation{Stopped: true}, nil); !errors.Is(err, worker.ErrLeaseLost) {
			t.Fatal("stale completion", err)
		}
		var state string
		db.Table("live_operations").Select("status").Where("run_id=? AND operation_key='a'", r.RunID).Row().Scan(&state)
		if state != "STARTED" {
			t.Fatal("stale model state mutated")
		}
	})
	t.Run("unknown stop quarantines quota", func(t *testing.T) {
		r := makeRun("unknown")
		p := basePipeline
		p.Workflow.Generator = liveGenerateFunc(func(context.Context, agent.Profile, string) (agent.Generation, error) {
			return agent.Generation{Stopped: false}, errors.New("synthetic stop unknown")
		})
		w := worker.Worker{Store: leases, ID: p.WorkerID, LeaseSeconds: 30, Heartbeat: time.Second}
		found, err := w.RunOnce(ctx, p.Execute)
		if !found || !errors.Is(err, worker.ErrTerminationUnconfirmed) {
			t.Fatal("unknown accepted", err)
		}
		var held bool
		var state, reason string
		db.Raw(`SELECT worker_id IS NOT NULL,state,stop_reason FROM runs WHERE id=?`, r.RunID).Row().Scan(&held, &state, &reason)
		if !held || state != "NEEDS_HUMAN" || reason != "TERMINATION_UNCONFIRMED" {
			t.Fatal("quarantine lost", held, state, reason)
		}
		usage, err := (Team{DB: db}).Usage(ctx, project, owner)
		if err != nil || usage.ReservedUnits < 1 {
			t.Fatal("uncertain quota released", usage, err)
		}
	})
	t.Run("cancelled model confirms stop", func(t *testing.T) {
		r := makeRun("cancel")
		p := basePipeline
		p.Workflow.Generator = liveGenerateFunc(func(context.Context, agent.Profile, string) (agent.Generation, error) {
			_, err := store.CancelRun(ctx, project, owner, r.RunID)
			if err != nil {
				return agent.Generation{Stopped: true}, err
			}
			return agent.Generation{Stopped: true}, context.Canceled
		})
		w := worker.Worker{Store: leases, ID: p.WorkerID, LeaseSeconds: 30, Heartbeat: time.Second}
		found, err := w.RunOnce(ctx, p.Execute)
		if !found || err != nil {
			t.Fatal("cancel failed", err)
		}
		var state string
		db.Table("runs").Select("state").Where("id=?", r.RunID).Row().Scan(&state)
		if state != "CANCELLED" {
			t.Fatal(state)
		}
	})
	t.Run("pending model never replays", func(t *testing.T) {
		r := makeRun("orphan")
		claim, found, err := leases.Claim(ctx, "live-test", 30)
		if err != nil || !found {
			t.Fatal(err)
		}
		p := basePipeline
		calls := 0
		p.Workflow.Generator = liveGenerateFunc(func(context.Context, agent.Profile, string) (agent.Generation, error) {
			calls++
			return agent.Generation{Stopped: true}, nil
		})
		var cfg []byte
		db.Table("policy_versions").Select("config_json").Limit(1).Row().Scan(&cfg)
		config := liveDigest([]any{p.Workflow.ConfigDigest, strings.Repeat("a", 40), "fixture", json.RawMessage(cfg), nil})
		if err := db.Exec(`INSERT INTO live_workflows(run_id,config_digest) VALUES(?,?)`, r.RunID, config).Error; err != nil {
			t.Fatal(err)
		}
		s := liveSession{p, claim}
		if err := s.reserve(ctx, "planner", primary, "input"); err != nil {
			t.Fatal(err)
		}
		_, err = p.Execute(ctx, claim)
		if !errors.Is(err, worker.ErrTerminationUnconfirmed) || calls != 0 {
			t.Fatal("orphan replay", err, calls)
		}
	})
	t.Run("configuration change invalidates approval", func(t *testing.T) {
		r := makeRun("config-change")
		p := basePipeline
		calls := 0
		p.Workflow.Generator = liveGenerateFunc(func(context.Context, agent.Profile, string) (agent.Generation, error) {
			calls++
			return agent.Generation{Stopped: true, SessionID: "fixture", Text: `{"summary":"Deduplicate","scope":["credit.go"]}`}, nil
		})
		w := worker.Worker{Store: leases, ID: p.WorkerID, LeaseSeconds: 30, Heartbeat: time.Second}
		found, err := w.RunOnce(ctx, p.Execute)
		if !found || err != nil {
			t.Fatal(err)
		}
		run, err := store.RunStatus(ctx, project, owner, r.RunID)
		if err != nil || run.PlanDigest == nil {
			t.Fatal("missing plan", err)
		}
		if _, err = store.Approve(ctx, project, owner, r.RunID, task.Approval{Kind: "plan", Decision: "approved", ExpectedVersion: run.StateVersion, BaseSHA: run.BaseSHA, PlanDigest: *run.PlanDigest, PolicyDigest: run.PolicyDigest}); err != nil {
			t.Fatal(err)
		}
		p.Workflow.ConfigDigest = "changed-image-or-model"
		found, err = w.RunOnce(ctx, p.Execute)
		if !found || err != nil || calls != 1 {
			t.Fatal("changed config dispatched model", calls, err)
		}
		run, err = store.RunStatus(ctx, project, owner, r.RunID)
		if err != nil || run.State != "NEEDS_HUMAN" {
			t.Fatal("changed config accepted", run.State, err)
		}
	})

	t.Run("forged verification cannot grant READY", func(t *testing.T) {
		r := makeRun("forged-ready")
		claim, found, err := leases.Claim(ctx, "live-test", 30)
		if err != nil || !found {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO live_workflows(run_id,config_digest) VALUES(?,'fixture')`, r.RunID).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`UPDATE runs SET state='IMPLEMENTING',candidate_sha='forged',tests_digest='forged' WHERE id=?`, r.RunID).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO run_verifications VALUES(?,?,'forged','forged',true,'{}')`, r.RunID, claim.Fence).Error; err != nil {
			t.Fatal(err)
		}
		if ok, err := leases.Finish(ctx, "live-test", claim, "READY_FOR_PR"); err == nil || ok {
			t.Fatal("incomplete live evidence granted READY")
		}
		var state string
		db.Table("runs").Select("state").Where("id=?", r.RunID).Row().Scan(&state)
		if state != "IMPLEMENTING" {
			t.Fatal("failed gate changed state", state)
		}
	})

}
