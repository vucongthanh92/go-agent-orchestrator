package postgres

import (
	"os"
	"strings"
	"testing"
)

func TestRecoveryFencesUnknownRuntime(t *testing.T) {
	dsn := os.Getenv("RECOVERY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires agent_orchestrator_test_recovery_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_recovery_") {
		t.Fatal("unexpected schema")
	}
	store := Leases{DB: db}
	run, found, err := store.Claim(ctx, "lost-worker", 30)
	if err != nil || !found {
		t.Fatalf("claim failed %t %v", found, err)
	}
	if err := db.Exec("UPDATE runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		count, err := store.QuarantineExpired(ctx)
		want := int64(1)
		if i == 1 {
			want = 0
		}
		if err != nil || count != want {
			t.Fatalf("quarantine count %d expected %d err %v", count, want, err)
		}
	}
	if ok, err := store.Renew(ctx, "lost-worker", run, 30); err != nil || ok {
		t.Fatalf("stale worker renewed %t %v", ok, err)
	}
	if _, found, err := store.Claim(ctx, "replacement", 30); err != nil || found {
		t.Fatalf("unknown runtime was duplicated %t %v", found, err)
	}
	var state string
	var held bool
	if err := db.Raw("SELECT state,worker_id IS NOT NULL FROM runs WHERE id=?", run.ID).Row().Scan(&state, &held); err != nil || state != "NEEDS_HUMAN" || !held {
		t.Fatalf("unexpected quarantine state %s %t %v", state, held, err)
	}
}
