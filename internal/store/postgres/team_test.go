package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestTeamQuotaConcurrency(t *testing.T) {
	dsn := os.Getenv("TEAM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_team_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_team_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const user = "00000000-0000-0000-0000-000000000002"
	if err := db.Exec("INSERT INTO project_members VALUES (?,?,'developer')", project, user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES (?,?,10)", project, user).Error; err != nil {
		t.Fatal(err)
	}
	team := Team{DB: db}
	if _, err := team.Authorize(ctx, "00000000-0000-0000-0000-000000000099", user, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-project access allowed: %v", err)
	}
	var wg sync.WaitGroup
	results := make(chan Reservation, 8)
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := team.Reserve(context.Background(), project, user, "same-operation", 8)
			results <- r
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	id := ""
	for r := range results {
		if id == "" {
			id = r.ID
		}
		if id != r.ID {
			t.Fatal("duplicate reservation")
		}
	}
	if _, err := team.Reserve(ctx, project, user, "over-budget", 3); !errors.Is(err, ErrQuota) {
		t.Fatalf("quota bypass: %v", err)
	}
	for range 2 {
		if err := team.Settle(ctx, project, user, id, 5); err != nil {
			t.Fatal(err)
		}
	}
	var used, reserved int64
	if err := db.Raw("SELECT used_units,reserved_units FROM quota_accounts WHERE project_id=? AND user_id=?", project, user).Row().Scan(&used, &reserved); err != nil || used != 5 || reserved != 0 {
		t.Fatalf("settlement used=%d reserved=%d err=%v", used, reserved, err)
	}
	// Distinct operations race for the remaining five units.
	var raceWG sync.WaitGroup
	winners := make(chan Reservation, 2)
	failures := make(chan error, 2)
	for _, key := range []string{"race-a", "race-b"} {
		raceWG.Add(1)
		go func(key string) {
			defer raceWG.Done()
			reservation, err := team.Reserve(ctx, project, user, key, 4)
			if err != nil {
				failures <- err
			} else {
				winners <- reservation
			}
		}(key)
	}
	raceWG.Wait()
	close(winners)
	close(failures)
	if len(winners) != 1 || len(failures) != 1 {
		t.Fatalf("budget race produced %d successes and %d failures", len(winners), len(failures))
	}
	for err := range failures {
		if !errors.Is(err, ErrQuota) {
			t.Fatal(err)
		}
	}
}
