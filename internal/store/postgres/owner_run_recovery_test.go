package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

func TestOwnerRunRecovery(t *testing.T) {
	dsn := os.Getenv("OWNER_RECOVERY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated agent_orchestrator_test_owner_recovery_* schema")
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
	if !strings.HasPrefix(schema, "agent_orchestrator_test_owner_recovery_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	const workerID = "appliance-recovery-test"
	must(db.Exec("UPDATE runs SET state='NEEDS_HUMAN'").Error)
	must(db.Exec("UPDATE local_installation SET owner_id=? WHERE id=1", owner).Error)
	must(db.Exec("INSERT INTO project_members VALUES(?,?,'project_lead') ON CONFLICT DO NOTHING", project, owner).Error)
	team, tasks := Team{DB: db}, Tasks{DB: db, TeamAccess: true}
	must(team.SetMember(ctx, project, owner, owner, "project_lead", 8))
	leases := Leases{DB: db, EnforceQuota: true, ApplianceFixtureOnly: true}
	store := GitHubOwner{DB: db}
	state := func(id string) task.RunStatus {
		t.Helper()
		status, err := tasks.RunStatus(ctx, project, owner, id)
		must(err)
		return status
	}
	used := int64(0)
	for _, action := range []string{"retry", "reassign", "cancel"} {
		t.Run(action, func(t *testing.T) {
			request := task.Intake{Title: "Offline recovery", BaseSHA: strings.Repeat("a", 40), FixtureID: "duplicate-credit-v1"}
			initial, err := tasks.Create(ctx, project, owner, action, request)
			must(err)
			claim, found, err := leases.Claim(ctx, workerID, 30)
			must(err)
			if !found || claim.ID != initial.RunID {
				t.Fatal("expected initial claim")
			}
			job := "appliance-base-" + claim.ID
			must(db.Exec(`INSERT INTO steps(id,run_id,role,stage,attempt,status,runtime,operation_key)
			    VALUES(gen_random_uuid(),?,'test_executor','appliance_base',1,'STARTED','docker@test',?)`, claim.ID, job).Error)
			ok, err := leases.Quarantine(ctx, workerID, claim)
			must(err)
			if !ok {
				t.Fatal("claim not quarantined")
			}
			version := state(claim.ID).StateVersion
			input := RunRecoveryRequest{Action: action, ExpectedVersion: &version}
			if action == "reassign" {
				model := func(role agent.Role, kind agent.ExecutionKind) agent.RoleAssignment {
					return agent.RoleAssignment{Role: role, Kind: kind, Agent: &agent.AssignedAgent{ProfileID: "codex-primary", Runtime: "codex", Model: agent.Model{ProviderID: "openai", ID: "fixture-model"}}}
				}
				input.Assignments = []agent.RoleAssignment{
					model(agent.Planner, agent.ModelText), model(agent.TestAuthor, agent.ModelText), model(agent.Developer, agent.IsolatedRuntime),
					{Role: agent.TestExecutor, Kind: agent.DockerTests}, model(agent.Reviewer, agent.ModelText), {Role: agent.Publisher, Kind: agent.GoGitHub},
				}
			}
			// A fresh DB pool represents the restarted trusted worker.
			reopened, closeReopened, err := Open(ctx, dsn)
			must(err)
			defer closeReopened()
			restarted := Leases{DB: reopened}
			must(restarted.ConfirmApplianceStops(ctx, workerID, func(context.Context, string) bool { return false }))
			if _, err := store.RecoverRun(ctx, project, owner, claim.ID, action, input); !errors.Is(err, ErrRecoveryBlocked) {
				t.Fatalf("unknown stop accepted: %v", err)
			}
			usage, err := team.Usage(ctx, project, owner)
			must(err)
			if usage.ReservedUnits != 1 || usage.UsedUnits != used || state(claim.ID).RecoveryStopConfirmedAt != nil {
				t.Fatalf("quarantine or reservation changed: %+v", usage)
			}
			must(restarted.ConfirmApplianceStops(ctx, workerID, func(_ context.Context, id string) bool { return id == job }))
			confirmed := state(claim.ID)
			if confirmed.RecoveryStopConfirmedAt == nil || confirmed.State != "NEEDS_HUMAN" {
				t.Fatalf("proof changed disposition: %+v", confirmed)
			}
			if _, err := store.RecoverRun(ctx, project, owner, claim.ID, action, input); !errors.Is(err, ErrRecoveryBlocked) {
				t.Fatalf("stale version accepted: %v", err)
			}
			version = confirmed.StateVersion
			id, err := store.RecoverRun(ctx, project, owner, claim.ID, action, input)
			must(err)
			replayed, err := (GitHubOwner{DB: reopened}).RecoverRun(ctx, project, owner, claim.ID, action, input)
			must(err)
			if id != replayed {
				t.Fatal("replay created a new run")
			}
			changed := input
			changed.ExpectedVersion = &confirmed.StateVersion
			changed.Action, changed.Assignments = "cancel", nil
			if action == "cancel" {
				changed.Action = "retry"
			}
			if _, err := store.RecoverRun(ctx, project, owner, claim.ID, action, changed); !errors.Is(err, inbox.ErrConflict) {
				t.Fatalf("changed idempotent action accepted: %v", err)
			}
			if _, err := store.RecoverRun(ctx, project, owner, claim.ID, action+"-new-key", input); !errors.Is(err, ErrRecoveryBlocked) {
				t.Fatalf("duplicate action accepted: %v", err)
			}
			used++
			usage, err = team.Usage(ctx, project, owner)
			must(err)
			if usage.ReservedUnits != 0 || usage.UsedUnits != used {
				t.Fatalf("reservation not settled exactly once: %+v", usage)
			}
			if action == "cancel" {
				if id != claim.ID || state(id).State != "CANCELLED" {
					t.Fatal("expected old run cancelled")
				}
				return
			}
			fresh := state(id)
			if id == claim.ID || fresh.State != "QUEUED" || fresh.TaskID != initial.TaskID || fresh.BaseSHA != request.BaseSHA ||
				fresh.PlanDigest != nil || fresh.TestsDigest != nil || fresh.CandidateSHA != nil {
				t.Fatalf("fresh attempt inherited evidence or lost binding: %+v", fresh)
			}
			var payload []byte
			must(db.Raw("SELECT recovery_intake FROM runs WHERE id=? AND recovery_parent_id=?", id, claim.ID).Row().Scan(&payload))
			var snapshot task.Intake
			must(json.Unmarshal(payload, &snapshot))
			if action == "reassign" && (snapshot.AssignmentRevision != 1 || snapshot.Runtime != "assigned-cli" || !snapshot.ValidRuntime()) {
				t.Fatalf("invalid reassignment snapshot: %+v", snapshot)
			}
			if action == "retry" {
				// A relaunched worker must reserve a new, distinct unit for this run.
				next, found, err := leases.Claim(ctx, workerID, 30)
				must(err)
				if !found || next.ID != id {
					t.Fatal("fresh attempt was not claimable")
				}
				usage, err := team.Usage(ctx, project, owner)
				must(err)
				if usage.ReservedUnits != 1 {
					t.Fatal("fresh attempt did not hold its own budget")
				}
				finished, err := leases.Finish(ctx, workerID, next, "NEEDS_HUMAN")
				must(err)
				if !finished {
					t.Fatal("fresh attempt did not finish")
				}
				used++
			} else {
				if _, found, err := leases.Claim(ctx, workerID, 30); err != nil || found || state(id).State != "NEEDS_HUMAN" {
					t.Fatalf("offline appliance must hand off reassigned CLI work: %v", err)
				}
			}
		})
	}
}
