package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/httpapi"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

func TestPostgresIntakeIdempotency(t *testing.T) {
	dsn := os.Getenv("INTAKE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable migrated and seeded PostgreSQL schema")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	defer pool.Close()
	var schema string
	if err := pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil ||
		!strings.HasPrefix(schema, "m2_intake_check_") {
		t.Fatal("requires a disposable m2_intake_check_* schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	const token = "test-token-abcdefghijklmnopqrstuvwxyz"
	handler, err := httpapi.NewIntake(postgres.Tasks{Pool: pool}, project, owner, token)
	if err != nil {
		t.Fatal(err)
	}
	send := func(title string) *httptest.ResponseRecorder {
		payload := fmt.Sprintf(`{"title":%q,"description":"fixture","base_sha":"%s"}`, title, strings.Repeat("a", 40))
		r := httptest.NewRequest(http.MethodPost, "/v1/projects/"+project+"/tasks", strings.NewReader(payload))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Idempotency-Key", "http-intake-fixture")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const callers = 8
	replies := make(chan *httptest.ResponseRecorder, callers)
	start := make(chan struct{})
	for range callers {
		go func() {
			<-start
			replies <- send("Synthetic task")
		}()
	}
	close(start)
	var first task.Receipt
	for range callers {
		reply := <-replies
		var got task.Receipt
		if reply.Code != http.StatusAccepted || json.Unmarshal(reply.Body.Bytes(), &got) != nil ||
			got.TaskID == "" || got.RunID == "" || got.State != "QUEUED" {
			t.Fatalf("unexpected response: %d %s", reply.Code, reply.Body)
		}
		if first.TaskID == "" {
			first = got
		} else if got != first {
			t.Fatalf("concurrent replay produced different IDs: %+v vs %+v", got, first)
		}
	}
	replay := send("Synthetic task")
	var got task.Receipt
	if replay.Code != http.StatusAccepted || json.Unmarshal(replay.Body.Bytes(), &got) != nil || got != first {
		t.Fatalf("sequential replay did not return the same receipt: %s", replay.Body)
	}
	if got := send("Different payload"); got.Code != http.StatusConflict {
		t.Fatalf("changed payload got %d, want 409", got.Code)
	}
	var tasks, runs, audit int
	err = pool.QueryRow(ctx, `SELECT
	    (SELECT count(*) FROM tasks WHERE request_key = 'http-intake-fixture'),
	    (SELECT count(*) FROM runs WHERE task_id = $1::text::uuid),
	    (SELECT count(*) FROM audit_events WHERE run_id = $2::text::uuid AND event_type = 'TASK_ENQUEUED')`,
		first.TaskID, first.RunID).Scan(&tasks, &runs, &audit)
	if err != nil || tasks != 1 || runs != 1 || audit != 1 {
		t.Fatalf("task/run/audit = %d/%d/%d, err %v", tasks, runs, audit, err)
	}
}
