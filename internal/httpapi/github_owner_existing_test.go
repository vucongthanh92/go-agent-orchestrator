package httpapi

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func TestGitHubOwnerExisting(t *testing.T) {
	dsn := os.Getenv("GITHUB_UI_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires empty migrated agent_orchestrator_test_github_ui_* schema")
	}
	db, closeDB, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_github_ui_") {
		t.Fatal("unexpected fixture schema")
	}
	var n int64
	if err := db.Table("users").Count(&n).Error; err != nil || n != 0 {
		t.Fatal("empty fixture required")
	}
	var user string
	if err := db.Raw("INSERT INTO users VALUES(gen_random_uuid(),'legacy-subject','Existing local owner') RETURNING id::text").Row().Scan(&user); err != nil {
		t.Fatal(err)
	}
	vault, _ := auth.NewVault(bytes.Repeat([]byte{31}, 32))
	store := postgres.GitHubOwner{DB: db, Vault: vault}
	if _, err := store.IssueSetup(t.Context(), ""); err == nil {
		t.Fatal("existing user was linked implicitly")
	}
	if _, err := store.IssueSetup(t.Context(), "00000000-0000-0000-0000-000000000099"); err == nil {
		t.Fatal("unknown user accepted")
	}
	code, err := store.IssueSetup(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE owner_setup_codes SET expires_at=clock_timestamp()-interval '1 second'").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.Start(t.Context(), code); err == nil {
		t.Fatal("expired setup accepted")
	}
	old, err := store.IssueSetup(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	code, err = store.IssueSetup(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Start(t.Context(), old); err == nil {
		t.Fatal("replaced setup accepted")
	}
	start, err := store.Start(t.Context(), code)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := store.Consume(t.Context(), start.State, start.Browser)
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.Finish(t.Context(), flow, gh.LoginGrant{Identity: gh.Identity{ID: 123, Login: "different-login-name"}, Token: "synthetic-existing-token"})
	if err != nil || session.UserID != user {
		t.Fatal("explicit existing owner linkage failed")
	}
	var saved struct{ ExternalSubject, DisplayName string }
	if err := db.Table("users").Where("id=?", user).Take(&saved).Error; err != nil || saved.ExternalSubject != "legacy-subject" || saved.DisplayName != "Existing local owner" {
		t.Fatal("legacy user identity overwritten")
	}
}
