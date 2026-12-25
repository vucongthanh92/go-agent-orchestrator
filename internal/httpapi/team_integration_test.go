package httpapi

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
)

func TestTeamHTTPIsolation(t *testing.T) {
	dsn := os.Getenv("TEAM_HTTP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_http_* schema")
	}
	db, closeDB, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if err := db.Raw("SELECT current_schema()").Row().Scan(&schema); err != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_http_") {
		t.Fatal("unexpected schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	const outsider = "00000000-0000-0000-0000-000000000008"
	const viewer = "00000000-0000-0000-0000-000000000009"
	queries := []string{
		"INSERT INTO users(id,external_subject,display_name) VALUES ('" + outsider + "','outsider','outsider'),('" + viewer + "','viewer','viewer')",
		"INSERT INTO project_members VALUES ('" + project + "','" + owner + "','developer'),('" + project + "','" + viewer + "','viewer')",
	}
	for _, query := range queries {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	tokens := []struct{ user, token string }{
		{owner, strings.Repeat("a", 40)}, {outsider, strings.Repeat("b", 40)}, {viewer, strings.Repeat("c", 40)},
	}
	for _, credential := range tokens {
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(credential.token)))
		if err := db.Exec("INSERT INTO api_tokens(digest,user_id,expires_at) VALUES (?,?::text::uuid,clock_timestamp()+interval '1 hour')", digest, credential.user).Error; err != nil {
			t.Fatal(err)
		}
	}
	handler := NewTeam(db)
	for _, tc := range []struct {
		method, path, token string
		code                int
	}{
		{"GET", "/v1/tasks/00000000-0000-0000-0000-000000000005", tokens[0].token, 200},
		{"GET", "/v1/tasks/00000000-0000-0000-0000-000000000005", tokens[1].token, 404},
		{"POST", "/v1/runs/00000000-0000-0000-0000-000000000006/cancel", tokens[2].token, 404},
		{"GET", "/v1/runs/00000000-0000-0000-0000-000000000006", strings.Repeat("z", 40), 401},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body)
		}
	}
}
