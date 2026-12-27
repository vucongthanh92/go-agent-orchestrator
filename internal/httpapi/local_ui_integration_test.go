package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/webui"
	webassets "github.com/vucongthanh92/go-agent-orchestrator/web"
)

func TestLocalUIInboxAccess(t *testing.T) {
	dsn := os.Getenv("UI_INBOX_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable agent_orchestrator_test_ui_* schema")
	}
	db, closeDB, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	var schema string
	if db.Raw("SELECT current_schema()").Row().Scan(&schema) != nil || !strings.HasPrefix(schema, "agent_orchestrator_test_ui_") {
		t.Fatal("unexpected schema")
	}
	source := incomingSource("github")
	ui := postgres.LocalUI{DB: db}
	for _, query := range []string{
		"UPDATE projects SET canonical_url='https://github.com/fixture/repo' WHERE id='" + source.ProjectID + "'",
		"INSERT INTO users VALUES('00000000-0000-0000-0000-000000000009','ui-viewer','Viewer'),('00000000-0000-0000-0000-000000000010','ui-other-lead','Other lead')",
		"INSERT INTO project_members VALUES('" + source.ProjectID + "','" + source.OwnerID + "','project_lead'),('" + source.ProjectID + "','00000000-0000-0000-0000-000000000009','viewer'),('" + source.ProjectID + "','00000000-0000-0000-0000-000000000010','project_lead')",
	} {
		if db.Exec(query).Error != nil {
			t.Fatal("bootstrap failed")
		}
	}
	if _, err := ui.IssuePairCode(t.Context(), source.ProjectID, "00000000-0000-0000-0000-000000000009"); err == nil {
		t.Fatal("viewer issued write-capable pairing")
	}
	store := postgres.Incoming{DB: db}
	if err := store.RegisterSource(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	ingress, err := NewIngress(store, []inbox.Source{source})
	if err != nil {
		t.Fatal(err)
	}
	public := httptest.NewServer(ingress)
	defer public.Close()
	seed := func(id, title string) {
		raw := bytes.ReplaceAll(githubIncoming(title, "2026-12-28T12:00:00Z"), []byte(`"id":456`), []byte(`"id":`+id))
		r := httptest.NewRequest("POST", "/webhooks/github/"+source.ID, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-GitHub-Event", "issues")
		r.Header.Set("X-GitHub-Delivery", "ui-"+id)
		r.Header.Set("X-Hub-Signature-256", signIncoming(raw, source.Secret))
		w := httptest.NewRecorder()
		ingress.ServeHTTP(w, r)
		if w.Code != 202 {
			t.Fatalf("seed %d", w.Code)
		}
	}
	seed("456", "Signed Inbox request")
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	local, err := NewLocalUI(db, LocalUIConfig{Origin: origin, IngressBaseURL: public.URL})
	if err != nil {
		t.Fatal(err)
	}
	private := NewTeam(db)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/ui/") {
			local.ServeHTTP(w, r)
		} else {
			private.ServeHTTP(w, r)
		}
	})
	server.Config.Handler = handler
	if os.Getenv("UI_BROWSER_TEST") == "1" {
		assets, e := webassets.Files()
		if e != nil {
			t.Fatal("build web assets and use -tags webassets")
		}
		combined, e := webui.New(handler, assets)
		if e != nil {
			t.Fatal(e)
		}
		server.Config.Handler = combined
	}
	server.Start()
	defer server.Close()
	request := func(method, path, body, csrf, requestOrigin string, cookie *http.Cookie) (int, []byte, []*http.Cookie) {
		r, e := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		r.Header.Set("Content-Type", "application/json")
		if requestOrigin != "" {
			r.Header.Set("Origin", requestOrigin)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		r.Header.Set("Idempotency-Key", "local-ui-test")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		response, e := server.Client().Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer response.Body.Close()
		raw, e := io.ReadAll(response.Body)
		if e != nil {
			t.Fatal(e)
		}
		return response.StatusCode, raw, response.Cookies()
	}
	if code, _, _ := request("GET", "/v1/ui/session", "", "", "", nil); code != 401 {
		t.Fatal("unauthenticated session accepted")
	}
	pair, err := ui.IssuePairCode(t.Context(), source.ProjectID, source.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"code": pair.Code})
	if code, _, _ := request("POST", "/v1/ui/session", string(payload), "", "https://evil.invalid", nil); code != 403 {
		t.Fatal("foreign origin paired")
	}
	if code, _, _ := request("POST", "/v1/ui/session", string(payload), "", "", nil); code != 403 {
		t.Fatal("missing origin paired")
	}
	status, raw, cookies := request("POST", "/v1/ui/session", string(payload), "", origin, nil)
	if status != 200 || len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/v1/ui" {
		t.Fatalf("invalid session cookie status %d", status)
	}
	if bytes.Contains(raw, []byte(`"token"`)) || bytes.Contains(raw, []byte(pair.Code)) {
		t.Fatal("credential in JSON")
	}
	var session postgres.UISession
	if json.Unmarshal(raw, &session) != nil || session.ProjectID != source.ProjectID {
		t.Fatal("invalid scope")
	}
	cookie := cookies[0]
	if code, _, _ := request("POST", "/v1/ui/session", string(payload), "", origin, nil); code != 401 {
		t.Fatal("pair code replay accepted")
	}
	if code, _, _ := request("GET", "/v1/projects/"+source.ProjectID+"/inbox", "", "", "", cookie); code != 401 {
		t.Fatal("local cookie granted bearer API access")
	}
	if code, _, _ := request("POST", "/v1/ui/publish", "{}", session.CSRF, origin, cookie); code != 404 {
		t.Fatal("publication granted")
	}
	if code, _, _ := request("GET", "/v1/ui/sources", "", "", "https://evil.invalid", cookie); code != 403 {
		t.Fatal("foreign origin read session data")
	}
	if code, body, _ := request("GET", "/v1/ui/sources", "", "", "", cookie); code != 200 || bytes.Contains(body, source.Secret) || !bytes.Contains(body, []byte(`"deliveries":1`)) {
		t.Fatal("source metadata leaked or missing")
	}

	foreign := source
	foreign.ID = "00000000-0000-0000-0000-000000000055"
	foreign.ProjectID = "00000000-0000-0000-0000-000000000088"
	foreign.ContainerID = "989"
	if db.Exec("INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES(?,'00000000-0000-0000-0000-000000000001','fixture','other','https://github.com/fixture/other','main')", foreign.ProjectID).Error != nil {
		t.Fatal("foreign project setup")
	}
	if db.Exec("INSERT INTO project_members VALUES(?,?,'project_lead')", foreign.ProjectID, source.OwnerID).Error != nil {
		t.Fatal("foreign membership")
	}
	if store.RegisterSource(t.Context(), foreign) != nil {
		t.Fatal("foreign source")
	}
	change := inbox.Change{ExternalID: "989", Key: "8", Title: "Outside project request", Body: "Synthetic outside scope", State: "open", URL: "https://github.com/fixture/other/issues/8", UpdatedAt: pair.ExpiresAt}
	if store.Receive(t.Context(), foreign.ID, "foreign-delivery", inbox.Digest([]byte("foreign")), &change) != nil {
		t.Fatal("foreign seed")
	}
	outside, e := (postgres.Tasks{DB: db}).Inbox(t.Context(), foreign.ProjectID, source.OwnerID, "")
	if e != nil || len(outside) != 1 {
		t.Fatal("foreign item missing")
	}
	if code, body, _ := request("GET", "/v1/ui/inbox?project_id="+foreign.ProjectID, "", "", "", cookie); code != 200 || bytes.Contains(body, []byte("Outside project request")) {
		t.Fatal("query widened project scope")
	}
	otherBody, _ := json.Marshal(map[string]string{"accepted_revision": outside[0].Revision, "base_sha": strings.Repeat("b", 40)})
	if code, _, _ := request("POST", "/v1/ui/inbox/"+outside[0].ID+"/tasks", string(otherBody), session.CSRF, origin, cookie); code != 404 {
		t.Fatal("session crossed project scope")
	}
	items, err := (postgres.Tasks{DB: db}).Inbox(t.Context(), source.ProjectID, source.OwnerID, "")
	if err != nil || len(items) != 1 {
		t.Fatal("missing Inbox")
	}
	item := items[0]
	create, _ := json.Marshal(map[string]string{"accepted_revision": item.Revision, "base_sha": strings.Repeat("b", 40)})
	path := "/v1/ui/inbox/" + item.ID + "/tasks"
	if code, _, _ := request("POST", path, string(create), "", origin, cookie); code != 403 {
		t.Fatal("missing CSRF accepted")
	}
	if code, _, _ := request("POST", path, string(create), session.CSRF, "https://evil.invalid", cookie); code != 403 {
		t.Fatal("foreign origin changed task")
	}
	var receipt task.Receipt
	for range 2 {
		code, body, _ := request("POST", path, string(create), session.CSRF, origin, cookie)
		var got task.Receipt
		if code != 202 || json.Unmarshal(body, &got) != nil {
			t.Fatalf("create status %d", code)
		}
		if receipt.TaskID != "" && got != receipt {
			t.Fatal("duplicate UI task")
		}
		receipt = got
	}
	items, _ = (postgres.Tasks{DB: db}).Inbox(t.Context(), source.ProjectID, source.OwnerID, "")
	if items[0].TaskID != receipt.TaskID || items[0].TaskState != "QUEUED" {
		t.Fatal("linked task missing after refresh")
	}
	if code, _, _ := request("POST", "/v1/ui/logout", "{}", session.CSRF, origin, cookie); code != 200 {
		t.Fatal("logout failed")
	}
	if code, _, _ := request("GET", "/v1/ui/inbox", "", "", "", cookie); code != 401 {
		t.Fatal("revoked session accepted")
	}
	expired, err := ui.IssuePairCode(t.Context(), source.ProjectID, source.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	if db.Table("local_ui_pairings").Where("digest=?", inbox.Digest([]byte(expired.Code))).Update("expires_at", "2000-01-01").Error != nil {
		t.Fatal("expiry setup")
	}
	if _, err := ui.Pair(t.Context(), expired.Code); err == nil {
		t.Fatal("expired pairing accepted")
	}
	raceCode, err := ui.IssuePairCode(t.Context(), source.ProjectID, source.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := ui.Pair(t.Context(), raceCode.Code); results <- e }()
	}
	wg.Wait()
	close(results)
	wins := 0
	for e := range results {
		if e == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatal("concurrent pairing reused")
	}

	expSessionCode, e := ui.IssuePairCode(t.Context(), source.ProjectID, source.OwnerID)
	if e != nil {
		t.Fatal(e)
	}
	expSession, e := ui.Pair(t.Context(), expSessionCode.Code)
	if e != nil {
		t.Fatal(e)
	}
	if db.Table("local_ui_sessions").Where("digest=?", inbox.Digest([]byte(expSession.Token))).Update("expires_at", "2000-01-01").Error != nil {
		t.Fatal("session expiry setup")
	}
	if _, e := ui.Session(t.Context(), expSession.Token); e == nil {
		t.Fatal("expired session accepted")
	}
	other, err := ui.IssuePairCode(t.Context(), source.ProjectID, "00000000-0000-0000-0000-000000000010")
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := ui.Pair(t.Context(), other.Code)
	if err != nil {
		t.Fatal(err)
	}
	if db.Table("project_members").Where("project_id=? AND user_id=?", source.ProjectID, otherSession.UserID).Update("role", "viewer").Error != nil {
		t.Fatal("role setup")
	}
	if _, err := ui.Session(t.Context(), otherSession.Token); err == nil {
		t.Fatal("downgraded session retained write scope")
	}
	if os.Getenv("UI_BROWSER_TEST") == "1" {
		seed("1001", "Desktop forwarding request")
		seed("1002", "Mobile forwarding request")
		codes := map[string]string{}
		for _, name := range []string{"desktop", "mobile"} {
			p, e := ui.IssuePairCode(t.Context(), source.ProjectID, source.OwnerID)
			if e != nil {
				t.Fatal(e)
			}
			codes[name] = p.Code
		}
		setup := filepath.Join(t.TempDir(), "browser-pairing.json")
		data, _ := json.Marshal(codes)
		if os.WriteFile(setup, data, 0600) != nil {
			t.Fatal("private browser setup")
		}
		cmd := exec.Command("npm", "exec", "--", "playwright", "test", "--config", "playwright.inbox.config.ts")
		cmd.Dir = "../../web"
		cmd.Env = append(os.Environ(), "UI_INBOX_BASE_URL="+server.URL, "UI_INBOX_BROWSER_SETUP="+setup)
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = &output
		if cmd.Run() != nil {
			redacted := output.String()
			for _, code := range codes {
				redacted = strings.ReplaceAll(redacted, code, "[REDACTED_PAIRING_CODE]")
			}
			t.Log(redacted)
			t.Fatal("live browser Inbox acceptance failed")
		}
		t.Log("paired desktop/mobile browser flow passed")
		var count int64
		if db.Table("inbox_task_links").Count(&count).Error != nil || count != 3 {
			t.Fatalf("browser tasks %d", count)
		}
	}
	var calls int64
	if db.Table("live_operations").Count(&calls).Error != nil || calls != 0 {
		t.Fatal("unexpected model operation")
	}
}
