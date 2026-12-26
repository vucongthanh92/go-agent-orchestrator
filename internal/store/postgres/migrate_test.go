package postgres

import (
	"os"
	"strings"
	"sync"
	"testing"
)

func TestMigrationSchemaGuard(t *testing.T) {
	for _, schema := range []string{"public", "other_project", "agent_orchestrator_test_;DROP SCHEMA public CASCADE"} {
		if _, err := Migrate(t.Context(), nil, schema); err == nil {
			t.Fatalf("accepted schema %q", schema)
		}
	}
}

func TestTrackedMigrations(t *testing.T) {
	dsn := os.Getenv("MIGRATION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires empty agent_orchestrator_test_migrations_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_migrations_") {
		t.Fatal("unexpected schema")
	}
	var tables int64
	if err := db.Raw("SELECT COUNT(*) FROM pg_tables WHERE schemaname=?", schema).Row().Scan(&tables); err != nil || tables != 0 {
		t.Fatal("migration test requires an empty schema")
	}
	var wg sync.WaitGroup
	counts := make(chan int, 2)
	failures := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			applied, err := Migrate(ctx, db, schema)
			counts <- len(applied)
			failures <- err
		}()
	}
	wg.Wait()
	close(counts)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	total, noop := 0, 0
	for count := range counts {
		total += count
		if count == 0 {
			noop++
		}
	}
	if total != 12 || noop != 1 {
		t.Fatalf("concurrent migration applied %d versions with %d no-ops", total, noop)
	}
	applied, err := Migrate(ctx, db, schema)
	if err != nil || len(applied) != 0 {
		t.Fatalf("replay changed schema %v %v", applied, err)
	}
	var versions int64
	if err := db.Table("schema_migrations").Count(&versions).Error; err != nil || versions != 12 {
		t.Fatalf("ledger mismatch %d %v", versions, err)
	}
	if err := db.Exec("UPDATE schema_migrations SET sha256='changed' WHERE version='000001_orchestration.up.sql'").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, db, schema); err == nil {
		t.Fatal("changed applied migration accepted")
	}
}
