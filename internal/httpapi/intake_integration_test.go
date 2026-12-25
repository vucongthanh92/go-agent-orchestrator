package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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
	db, closeDB, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	defer closeDB()
	var schema string
	if err := db.WithContext(ctx).Raw("SELECT current_schema()").Row().Scan(&schema); err != nil ||
		!strings.HasPrefix(schema, "agent_orchestrator_test_intake_") {
		t.Fatal("requires a disposable agent_orchestrator_test_intake_* schema")
	}
	const project = "00000000-0000-0000-0000-000000000003"
	const owner = "00000000-0000-0000-0000-000000000002"
	const token = "test-token-abcdefghijklmnopqrstuvwxyz"
	handler, err := httpapi.NewIntake(postgres.Tasks{DB: db}, project, owner, token)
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
	err = db.WithContext(ctx).Raw(`SELECT
	    (SELECT count(*) FROM tasks WHERE request_key = 'http-intake-fixture'),
	    (SELECT count(*) FROM runs WHERE task_id = ?::text::uuid),
	    (SELECT count(*) FROM audit_events WHERE run_id = ?::text::uuid AND event_type = 'TASK_ENQUEUED')`,
		first.TaskID, first.RunID).Row().Scan(&tasks, &runs, &audit)
	if err != nil || tasks != 1 || runs != 1 || audit != 1 {
		t.Fatalf("task/run/audit = %d/%d/%d, err %v", tasks, runs, audit, err)
	}
	for _, path := range []string{"/v1/tasks/" + first.TaskID, "/v1/runs/" + first.RunID} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("status query failed: %d %s", w.Code, w.Body)
		}
	}
	for range 2 {
		r := httptest.NewRequest(http.MethodPost, "/v1/runs/"+first.RunID+"/cancel", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusAccepted {
			t.Fatalf("cancel failed: %d %s", w.Code, w.Body)
		}
	}
	var cancelled int
	if err := db.WithContext(ctx).Raw("SELECT count(*) FROM audit_events WHERE run_id=? AND event_type='CANCEL_REQUESTED'", first.RunID).
		Row().Scan(&cancelled); err != nil || cancelled != 1 {
		t.Fatalf("expected one cancellation event: %d, %v", cancelled, err)
	}
}
