package postgres

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/worker"
)

func TestDispatchConcurrencyLimits(t *testing.T) {
	dsn := os.Getenv("DISPATCH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires agent_orchestrator_test_dispatch_* schema")
	}
	ctx := t.Context()
	db, closeDB, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_dispatch_") {
		t.Fatal("unexpected schema")
	}
	if err := db.Exec("UPDATE runs SET state='NEEDS_HUMAN'").Error; err != nil {
		t.Fatal(err)
	}
	const org = "00000000-0000-0000-0000-000000000001"
	// Four eligible runs. Two share a repository; two share their owner.
	for i := range 4 {
		user := fmt.Sprintf("10000000-0000-0000-0000-%012d", i+1)
		if i == 3 {
			user = "10000000-0000-0000-0000-000000000003"
		}
		project := fmt.Sprintf("20000000-0000-0000-0000-%012d", i+1)
		repo := fmt.Sprintf("https://example.invalid/limit-%d", i)
		if i == 1 {
			repo = "https://example.invalid/limit-0"
		}
		if err := db.Exec("INSERT INTO users(id,external_subject,display_name) VALUES(?::text::uuid,?,'fixture') ON CONFLICT DO NOTHING", user, user).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES(?::text::uuid,?::text::uuid,'fixture',?,?,'main')", project, org, project, repo).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO policy_versions(id,project_id,revision,config_json,digest,created_by) VALUES(gen_random_uuid(),?::text::uuid,1,'{}','fixture',?::text::uuid)", project, user).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO project_members VALUES(?::text::uuid,?::text::uuid,'developer')", project, user).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO quota_accounts(project_id,user_id,limit_units) VALUES(?::text::uuid,?::text::uuid,10)", project, user).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := (Tasks{DB: db}).Create(ctx, project, user, "dispatch", task.Intake{Title: "Limits", Description: "Synthetic", BaseSHA: strings.Repeat("a", 40)}); err != nil {
			t.Fatal(err)
		}
	}
	store := Leases{DB: db, EnforceQuota: true}
	claimed := make(chan worker.Claim, 8)
	failures := make(chan error, 8)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			run, found, err := store.Claim(ctx, fmt.Sprintf("limit-%d", i), 30)
			if err != nil {
				failures <- err
			}
			if found {
				claimed <- run
			}
		}(i)
	}
	wg.Wait()
	close(claimed)
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	if len(claimed) != 2 {
		t.Fatalf("global limit expected two claims, got %d", len(claimed))
	}
	for _, query := range []string{
		"SELECT COUNT(*) FROM (SELECT p.canonical_url FROM runs r JOIN projects p ON p.id=r.project_id WHERE r.worker_id IS NOT NULL GROUP BY p.canonical_url HAVING COUNT(*)>1) collisions",
		"SELECT COUNT(*) FROM (SELECT t.owner_id FROM runs r JOIN tasks t ON t.id=r.task_id WHERE r.worker_id IS NOT NULL GROUP BY t.owner_id HAVING COUNT(*)>1) collisions",
	} {
		var count int64
		if err := db.Raw(query).Row().Scan(&count); err != nil || count != 0 {
			t.Fatalf("concurrency invariant failed %d %v", count, err)
		}
	}
}
