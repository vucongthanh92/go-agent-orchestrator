package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

// A no-work claim is not proof that every queued run had its quota evaluated.
// Exercise each nonblocking lock path without changing full-flow assertions.
func TestQuotaTailContention(t *testing.T) {
	dsn := os.Getenv("DISPATCH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires agent_orchestrator_test_dispatch_* schema")
	}
	db, closeDB, err := Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_dispatch_") {
		t.Fatal("unexpected schema", err)
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	const run = "00000000-0000-0000-0000-000000000006"
	for _, query := range []string{
		"UPDATE runs SET state='NEEDS_HUMAN'",
		"INSERT INTO project_members VALUES('" + project + "','" + owner + "','project_lead')",
		"INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES('" + project + "','" + owner + "',0)",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ name, lock string }{
		{"no contention", ""},
		{"project row", "SELECT id FROM projects WHERE id='" + project + "' FOR UPDATE"},
		{"run row", "SELECT id FROM runs WHERE id='" + run + "' FOR UPDATE"},
		{"repository advisory", "SELECT pg_advisory_xact_lock(hashtextextended('repo/https://example.invalid/repo',0))"},
		{"owner advisory", "SELECT pg_advisory_xact_lock(hashtextextended('owner/" + owner + "',0))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := db.Exec("DELETE FROM audit_events WHERE run_id=?", run).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("UPDATE runs SET state='QUEUED',stop_reason=NULL WHERE id=?", run).Error; err != nil {
				t.Fatal(err)
			}
			var before struct{ FenceToken, StateVersion int64 }
			if err := db.Table("runs").Select("fence_token,state_version").Where("id=?", run).Take(&before).Error; err != nil {
				t.Fatal(err)
			}
			held := db.Begin()
			if held.Error != nil {
				t.Fatal(held.Error)
			}
			defer held.Rollback()
			if tc.lock != "" {
				if err := held.Exec(tc.lock).Error; err != nil {
					t.Fatal(err)
				}
			}
			w := worker.Worker{Store: Leases{DB: db, EnforceQuota: true}, ID: "quota-tail", LeaseSeconds: 30, Heartbeat: time.Second}
			attempt := func() {
				t.Helper()
				found, err := w.RunOnce(t.Context(), func(context.Context, worker.Claim) (string, error) {
					t.Error("exhausted work executed")
					return "NEEDS_HUMAN", nil
				})
				if err != nil || found {
					t.Fatalf("blocked dispatch found=%t err=%v", found, err)
				}
			}
			attempt()
			var state string
			if err := db.Table("runs").Select("state").Where("id=?", run).Row().Scan(&state); err != nil {
				t.Fatal(err)
			}
			if tc.lock != "" {
				if state != "QUEUED" {
					t.Fatalf("contended run mutated: %s", state)
				}
				var after struct{ FenceToken, StateVersion int64 }
				if err := db.Table("runs").Select("fence_token,state_version").Where("id=?", run).Take(&after).Error; err != nil || after != before {
					t.Fatal("contended version changed", after, err)
				}
				var count int64
				if err := db.Table("audit_events").Where("run_id=?", run).Count(&count).Error; err != nil || count != 0 {
					t.Fatal("contended dispatch wrote audit", count, err)
				}
			} else if state != "NEEDS_HUMAN" {
				t.Fatalf("uncontended quota rejection missing: %s", state)
			}
			if err := held.Rollback().Error; err != nil {
				t.Fatal(err)
			}
			attempt()
			attempt()
			var row struct {
				State, StopReason        string
				WorkerID                 *string
				LeaseUntil               *time.Time
				FenceToken, StateVersion int64
			}
			if err := db.Table("runs").Where("id=?", run).Take(&row).Error; err != nil {
				t.Fatal(err)
			}
			if row.State != "NEEDS_HUMAN" || row.StopReason != "QUOTA_OR_MEMBERSHIP_BLOCKED" || row.WorkerID != nil || row.LeaseUntil != nil || row.FenceToken != before.FenceToken || row.StateVersion != before.StateVersion+1 {
				t.Fatalf("invalid quota rejection %+v", row)
			}
			var events int64
			if err := db.Table("audit_events").Where("run_id=? AND event_type='DISPATCH_BLOCKED'", run).Count(&events).Error; err != nil || events != 1 {
				t.Fatal("quota rejection audit", events, err)
			}
			var reservations int64
			if err := db.Table("quota_reservations").Count(&reservations).Error; err != nil || reservations != 0 {
				t.Fatal("rejected dispatch reserved quota", reservations, err)
			}
			usage, err := (Team{DB: db}).Usage(t.Context(), project, owner)
			if err != nil || usage.UsedUnits != 0 || usage.ReservedUnits != 0 {
				t.Fatalf("quota changed %+v %v", usage, err)
			}
		})
	}
}
