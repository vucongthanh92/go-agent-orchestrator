package httpapi

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/integration/jira"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/webui"
	webassets "github.com/vucongthanh92/go-agent-orchestrator/web"
)

const fixtureCloudID = "55555555-5555-4555-8555-555555555555"

type offlineGitHub struct {
	mu             sync.Mutex
	verifiers      map[string]bool
	exchanges      int
	readMints      int
	readFailure    string
	issuesFailure  bool
	jiraFailure    string
	jiraRequests   int
	publishMints   int
	publishFailure string
}

func (f *offlineGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body := ""
	status := 200
	switch {
	case r.URL.String() == "https://github.com/login/oauth/access_token":
		if r.ParseForm() != nil || !f.verifiers[r.Form.Get("code_verifier")] || r.Form.Get("client_secret") != "offline-secret" {
			return nil, fmt.Errorf("offline PKCE contract rejected")
		}
		f.exchanges++
		body = `{"access_token":"offline-owner-token","token_type":"bearer","scope":"read:user","expires_in":3600}`
		if r.Form.Get("code") == "wrong-owner" {
			body = strings.ReplaceAll(body, "offline-owner-token", "offline-wrong-token")
		}
	case r.URL.String() == "https://api.github.com/user":
		body = `{"id":123,"login":"fixture-owner"}`
		if r.Header.Get("Authorization") == "Bearer offline-wrong-token" {
			body = `{"id":456,"login":"other-owner"}`
		}
	case r.URL.Host == "api.github.com" && r.URL.Path == "/user/repos":
		if r.URL.Query().Get("visibility") != "public" {
			return nil, fmt.Errorf("public filter required")
		}
		body = `[{"id":701,"full_name":"fixture/public","html_url":"https://github.com/fixture/public","default_branch":"main"}]`
	case r.URL.String() == "https://api.github.com/repositories/701":
		body = `{"id":701,"full_name":"fixture/public","html_url":"https://github.com/fixture/public","default_branch":"main"}`
	case r.URL.Host == "api.github.com" && r.URL.Path == "/repos/fixture/public/compare/"+strings.Repeat("a", 40)+"...refs/heads/main":
		body = fmt.Sprintf(`{"status":"ahead","merge_base_commit":{"sha":%q}}`, strings.Repeat("a", 40))
	case r.URL.Host == "api.github.com" && r.URL.Path == "/repos/fixture/public/compare/"+strings.Repeat("d", 40)+"...refs/heads/main":
		body = fmt.Sprintf(`{"status":"diverged","merge_base_commit":{"sha":%q}}`, strings.Repeat("c", 40))
	case r.URL.String() == "https://api.github.com/repositories/702":
		body = `{"id":702,"full_name":"fixture/private","html_url":"https://github.com/fixture/private","default_branch":"main","private":true}`
	case r.URL.String() == "https://api.github.com/repos/fixture/public/issues?state=all&per_page=1" && r.Header.Get("Authorization") == "Bearer offline-owner-token":
		body = `[]`
		if f.issuesFailure {
			status = 403
		}
	case r.URL.String() == "https://api.github.com/repos/fixture/private/issues?state=all&per_page=1" && r.Header.Get("Authorization") == "Bearer offline-private-issues":
		body = `[]`
	case r.URL.String() == "https://api.github.com/app/installations/91/access_tokens" && r.Method == "POST":
		f.readMints++
		var grant struct {
			Repositories []int64           `json:"repository_ids"`
			Permissions  map[string]string `json:"permissions"`
		}
		if json.NewDecoder(r.Body).Decode(&grant) != nil || len(grant.Repositories) != 1 || grant.Repositories[0] != 702 || len(grant.Permissions) != 1 || (grant.Permissions["contents"] != "read" && grant.Permissions["issues"] != "read") || strings.Count(r.Header.Get("Authorization"), ".") != 2 {
			return nil, fmt.Errorf("unexpected repository grant scope")
		}
		status = 201
		expires := time.Now().Add(time.Hour)
		permissions := `{"contents":"read","metadata":"read"}`
		switch f.readFailure {
		case "revoked":
			status = 404
		case "expired":
			expires = time.Now().Add(-time.Hour)
		case "write":
			permissions = `{"contents":"read","pull_requests":"write","metadata":"read"}`
		}
		token := "offline-private-read"
		if grant.Permissions["issues"] == "read" {
			token = "offline-private-issues"
			permissions = `{"issues":"read","metadata":"read"}`
		}
		body = fmt.Sprintf(`{"token":%q,"expires_at":%q,"permissions":%s}`, token, expires.UTC().Format(time.RFC3339), permissions)
	case r.URL.String() == "https://api.github.com/installation/repositories?per_page=2" && r.Method == "GET" && (r.Header.Get("Authorization") == "Bearer offline-private-read" || r.Header.Get("Authorization") == "Bearer offline-private-issues"):
		body = `{"total_count":1,"repositories":[{"id":702,"full_name":"fixture/private","html_url":"https://github.com/fixture/private","default_branch":"main","private":true}]}`
		if f.readFailure == "wrong-repo" {
			body = strings.Replace(body, "702", "703", 1)
		}
	case r.URL.Host == "api.github.com" && r.URL.Path == "/repos/fixture/private/compare/"+strings.Repeat("a", 40)+"...refs/heads/main" && r.Method == "GET" && r.Header.Get("Authorization") == "Bearer offline-private-read":
		body = fmt.Sprintf(`{"status":"ahead","merge_base_commit":{"sha":%q}}`, strings.Repeat("a", 40))
	case r.URL.Host == "api.github.com" && (r.URL.Path == "/app/installations/92/access_tokens" || r.URL.Path == "/app/installations/93/access_tokens") && r.Method == "POST":
		f.publishMints++
		var requested struct {
			Repositories []int64           `json:"repository_ids"`
			Permissions  map[string]string `json:"permissions"`
		}
		var claims struct {
			Issuer string `json:"iss"`
		}
		parts := strings.Split(r.Header.Get("Authorization"), ".")
		if len(parts) != 3 {
			return nil, fmt.Errorf("GitHub App JWT required")
		}
		encodedClaims, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil || json.Unmarshal(encodedClaims, &claims) != nil || claims.Issuer != "offline-publish-client" {
			return nil, fmt.Errorf("dedicated publish app required")
		}
		if json.NewDecoder(r.Body).Decode(&requested) != nil || len(requested.Repositories) != 1 || len(requested.Permissions) != 2 || requested.Permissions["contents"] != "write" || requested.Permissions["pull_requests"] != "write" {
			return nil, fmt.Errorf("unexpected publish scope")
		}
		repository := int64(702)
		if r.URL.Path == "/app/installations/93/access_tokens" {
			repository = 701
		}
		status = http.StatusCreated
		expires := time.Now().Add(time.Hour)
		permissions := `{"contents":"write","pull_requests":"write","metadata":"read"}`
		if requested.Repositories[0] != repository || f.publishFailure == "revoked" {
			status = http.StatusNotFound
		}
		switch f.publishFailure {
		case "expired":
			expires = time.Now().Add(-time.Second)
		case "overbroad":
			permissions = `{"contents":"write","pull_requests":"write","metadata":"read","administration":"write"}`
		case "read-only":
			permissions = `{"contents":"read","pull_requests":"write","metadata":"read"}`
		}
		body = fmt.Sprintf(`{"token":"offline-publish-%d","expires_at":%q,"permissions":%s}`, repository, expires.UTC().Format(time.RFC3339), permissions)
	case r.URL.String() == "https://api.github.com/installation/repositories?per_page=2" && r.Method == "GET" && r.Header.Get("Authorization") == "Bearer offline-publish-702":
		body = `{"total_count":1,"repositories":[{"id":702,"full_name":"fixture/private","html_url":"https://github.com/fixture/private","default_branch":"main","private":true}]}`
		if f.publishFailure == "wrong-repo" {
			body = strings.Replace(body, "702", "703", 1)
		}
	case r.URL.String() == "https://api.github.com/installation/repositories?per_page=2" && r.Method == "GET" && r.Header.Get("Authorization") == "Bearer offline-publish-701":
		body = `{"total_count":1,"repositories":[{"id":701,"full_name":"fixture/public","html_url":"https://github.com/fixture/public","default_branch":"main"}]}`
	case r.URL.Host == "api.atlassian.com" && r.Method == http.MethodGet:
		f.jiraRequests++
		email, token, ok := r.BasicAuth()
		if !ok || email != "fixture@example.test" || token != "offline-jira-token" {
			return nil, fmt.Errorf("Jira credential scope rejected")
		}
		switch r.URL.Path {
		case "/ex/jira/" + fixtureCloudID + "/rest/api/3/project/10001":
			body = `{"id":"10001"}`
			switch f.jiraFailure {
			case "wrong-project":
				body = `{"id":"10002"}`
			case "revoked":
				status = 401
			}
		case "/ex/jira/" + fixtureCloudID + "/rest/api/3/search/jql":
			if r.URL.Query().Get("jql") != "project = 10001" || r.URL.Query().Get("maxResults") != "1" || r.URL.Query().Get("fields") != "project" {
				return nil, fmt.Errorf("Jira search must be limited to the verified project")
			}
			body = `{"issues":[]}`
			if f.jiraFailure == "issues-denied" {
				status = 403
			}
		default:
			return nil, fmt.Errorf("unexpected Jira endpoint")
		}
	default:
		return nil, fmt.Errorf("unexpected offline provider endpoint")
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

type offlineLogin struct {
	gh.OAuth
	fake *offlineGitHub
}

func (f offlineLogin) Authorize(state, verifier string) string {
	f.fake.mu.Lock()
	f.fake.verifiers[verifier] = true
	f.fake.mu.Unlock()
	return f.OAuth.Authorize(state, verifier)
}

func TestGitHubOwnerOffline(t *testing.T) {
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
		t.Fatal("unexpected test schema")
	}
	var users int64
	if err := db.Table("users").Count(&users).Error; err != nil || users != 0 {
		t.Fatal("requires empty fixture schema")
	}
	vault, _ := auth.NewVault(bytes.Repeat([]byte{27}, 32))
	store := postgres.GitHubOwner{DB: db, Vault: vault}
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	fake := &offlineGitHub{verifiers: map[string]bool{}}
	login := offlineLogin{OAuth: gh.OAuth{ClientID: "offline-client", ClientSecret: "offline-secret", Callback: origin + callbackPath, Transport: fake}, fake: fake}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	reader, err := gh.NewRepositoryReader("offline-app-client", pemKey, fake)
	if err != nil {
		t.Fatal(err)
	}
	publishKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publishPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(publishKey)})
	if _, err := gh.NewRepositoryPublishVerifier("offline-app-client", publishPEM, reader, fake); err == nil {
		t.Fatal("read app client ID accepted for publication")
	}
	if _, err := gh.NewRepositoryPublishVerifier("offline-publish-client", pemKey, reader, fake); err == nil {
		t.Fatal("read app private key accepted for publication")
	}
	publishVerifier, err := gh.NewRepositoryPublishVerifier("offline-publish-client", publishPEM, reader, fake)
	if err != nil {
		t.Fatal(err)
	}
	jiraConnections, err := jira.NewConnections(strings.NewReader(`[{"cloud_id":"`+fixtureCloudID+`","email":"fixture@example.test","token":"offline-jira-token"}]`), fake)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewGitHubUI(db, GitHubUIConfig{Local: LocalUIConfig{Origin: origin}, Callback: origin + callbackPath, Vault: vault, Login: login, RepositoryRead: reader, PublishGrants: publishVerifier, JiraConnections: jiraConnections, SourceSync: true})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = handler
	if os.Getenv("GITHUB_UI_BROWSER_TEST") == "1" {
		assets, err := webassets.Files()
		if err != nil {
			t.Fatal("build assets with webassets tag")
		}
		server.Config.Handler, err = webui.New(handler, assets)
		if err != nil {
			t.Fatal(err)
		}
	}
	server.Start()
	defer server.Close()
	perform := func(method, path, body, csrf, key string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if method != "GET" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	assertCode := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("HTTP status %d want %d (%s)", w.Code, want, w.Body.String())
		}
	}
	cookie := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range w.Result().Cookies() {
			if c.Name == name {
				return c
			}
		}
		t.Fatal("missing cookie")
		return nil
	}
	start := func(setup string) (string, *http.Cookie) {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"setup_code": setup})
		w := perform("POST", "/v1/ui/auth/github/start", string(raw), "", "")
		assertCode(w, 200)
		var out map[string]string
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("start JSON")
		}
		u, _ := url.Parse(out["authorize_url"])
		if u.Host != "github.com" || u.Query().Get("scope") != "read:user" {
			t.Fatal("authorize scope")
		}
		c := cookie(w, flowCookie)
		if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != callbackPath {
			t.Fatal("flow cookie boundary")
		}
		return u.Query().Get("state"), c
	}
	callback := func(state, code string, c *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return perform("GET", callbackPath+"?state="+url.QueryEscape(state)+"&code="+url.QueryEscape(code), "", "", "", c)
	}
	setup, err := store.IssueSetup(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	assertCode(perform("POST", "/v1/ui/auth/github/start", `{"setup_code":"invalid"}`, "", ""), 403)
	// Denial consumes the flow but does not claim the installation or consume setup.
	state, flow := start(setup)
	denied := perform("GET", callbackPath+"?state="+state+"&error=access_denied", "", "", "", flow)
	assertCode(denied, 303)
	if !strings.Contains(denied.Header().Get("Location"), "result=denied") {
		t.Fatal("denial not reported")
	}
	assertCode(callback(state, "fixture-code", flow), 303)
	if fake.exchanges != 0 {
		t.Fatal("denied flow was exchanged")
	}
	state, flow = start(setup)
	forged := *flow
	forged.Value = strings.Repeat("0", 64)
	assertCode(callback(state, "fixture-code", &forged), 303)
	if fake.exchanges != 0 {
		t.Fatal("browser binding bypassed")
	}
	expiredState, expiredCookie := start(setup)
	if err := db.Exec("UPDATE github_login_flows SET expires_at=clock_timestamp()-interval '1 second' WHERE digest=?", inbox.Digest([]byte(expiredState))).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(callback(expiredState, "fixture-code", expiredCookie), 303)
	if fake.exchanges != 0 {
		t.Fatal("expired callback exchanged")
	}
	// The same callback races with itself; exactly one exchange/session may succeed.
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- callback(state, "fixture-code", flow) }()
	}
	wg.Wait()
	close(results)
	var owner *http.Cookie
	for w := range results {
		if w.Header().Get("Location") == origin+"/onboarding" {
			if owner != nil {
				t.Fatal("duplicate login")
			}
			owner = cookie(w, ownerCookie)
		}
	}
	if owner == nil || fake.exchanges != 1 {
		t.Fatal("single-use callback failed")
	}
	if !owner.HttpOnly || owner.SameSite != http.SameSiteStrictMode {
		t.Fatal("owner cookie boundary")
	}
	if _, err := store.IssueSetup(t.Context(), ""); err == nil {
		t.Fatal("claimed installation re-enrolled")
	}
	assertCode(perform("GET", "/v1/ui/session", "", "", "", owner), 409)
	// The browser cookie cannot authenticate the private bearer API.
	privateRequest := httptest.NewRequest("GET", origin+"/v1/projects/00000000-0000-0000-0000-000000000001/inbox", nil)
	privateRequest.AddCookie(owner)
	privateResponse := httptest.NewRecorder()
	NewTeam(db).ServeHTTP(privateResponse, privateRequest)
	assertCode(privateResponse, 401)
	assertCode(perform("GET", "/v1/ui/onboarding", "", "", "", owner, owner), 401)
	current, err := store.Session(t.Context(), owner.Value)
	if err != nil {
		t.Fatal(err)
	}
	// Stable provider identity, rather than email/login names, controls subsequent sign-in.
	state, flow = start("")
	wrong := callback(state, "wrong-owner", flow)
	if !strings.Contains(wrong.Header().Get("Location"), "result=failed") {
		t.Fatal("other GitHub identity accepted")
	}
	state, flow = start("")
	relogin := callback(state, "fixture-code", flow)
	assertCode(relogin, 303)
	newOwner := cookie(relogin, ownerCookie)
	newSession, err := store.Session(t.Context(), newOwner.Value)
	if err != nil || newSession.UserID != current.UserID {
		t.Fatal("identity did not resume owner")
	}
	mutation := func(path, body, key string) *httptest.ResponseRecorder {
		return perform("POST", "/v1/ui/"+path, body, current.CSRF, key, owner)
	}
	extractID := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		assertCode(w, 200)
		var out struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" {
			t.Fatal("missing resource receipt")
		}
		return out.ID
	}
	assertCode(perform("POST", "/v1/ui/onboarding/organizations", `{"name":"No CSRF"}`, "", "csrf", owner), 403)
	org := extractID(mutation("onboarding/organizations", `{"name":"Personal"}`, "create-org"))
	if replay := extractID(mutation("onboarding/organizations", `{"name":"Personal"}`, "create-org")); replay != org {
		t.Fatal("duplicate organization on replay")
	}
	assertCode(mutation("onboarding/organizations", `{"name":"Changed"}`, "create-org"), 409)
	ids := make(chan string, 2)
	failures := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := store.CreateOrganization(t.Context(), current.UserID, "concurrent-org", "Concurrent fixture")
			ids <- id
			failures <- err
		}()
	}
	wg.Wait()
	firstID, secondID := <-ids, <-ids
	if err := <-failures; err != nil {
		t.Fatal(err)
	}
	if err := <-failures; err != nil {
		t.Fatal(err)
	}
	if firstID == "" || firstID != secondID {
		t.Fatal("concurrent organization creation duplicated resource")
	}

	projectBody := fmt.Sprintf(`{"org_id":%q,"name":"Control plane"}`, org)
	project := extractID(mutation("onboarding/projects", projectBody, "create-project"))
	if replay := extractID(mutation("onboarding/projects", projectBody, "create-project")); replay != project {
		t.Fatal("duplicate project on replay")
	}
	assertCode(mutation("onboarding/active-project", fmt.Sprintf(`{"project_id":%q}`, project), ""), 403)
	assertCode(perform("GET", "/v1/ui/onboarding/repositories", "", "", "", owner), 200)
	assertCode(mutation("onboarding/repository", fmt.Sprintf(`{"project_id":%q,"repository_id":702}`, project), "private-repo"), 400)
	linkBody := fmt.Sprintf(`{"project_id":%q,"repository_id":701}`, project)
	if extractID(mutation("onboarding/repository", linkBody, "public-link")) != project {
		t.Fatal("wrong link")
	}
	assertCode(mutation("onboarding/repository", linkBody, "public-link"), 200)
	assertCode(mutation("onboarding/repository", linkBody, "second-link"), 409)
	assertCode(mutation("onboarding/active-project", fmt.Sprintf(`{"project_id":%q}`, project), ""), 200)
	assertCode(perform("GET", "/v1/ui/session", "", "", "", owner), 200)
	// Cross-organization/project scope and explicit preservation of legacy identities.
	var outsider, foreignOrg, foreignProject string
	if err := db.Raw("INSERT INTO users VALUES(gen_random_uuid(),'legacy-fixture','Legacy user') RETURNING id::text").Row().Scan(&outsider); err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("INSERT INTO organizations(id,name) VALUES(gen_random_uuid(),'Foreign') RETURNING id::text").Row().Scan(&foreignOrg); err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("INSERT INTO projects(id,org_id,repo_provider,repo_external_id,canonical_url,target_branch) VALUES(gen_random_uuid(),?,'github','fixture/public','https://github.com/fixture/public','legacy-main') RETURNING id::text", foreignOrg).Row().Scan(&foreignProject); err != nil {
		t.Fatal(err)
	}
	assertCode(mutation("onboarding/projects", fmt.Sprintf(`{"org_id":%q,"name":"Forbidden"}`, foreignOrg), "foreign-project"), 403)
	assertCode(mutation("onboarding/repository", fmt.Sprintf(`{"project_id":%q,"repository_id":701}`, foreignProject), "foreign-link"), 403)
	assertCode(mutation("onboarding/active-project", fmt.Sprintf(`{"project_id":%q}`, foreignProject), ""), 403)
	manualBody := fmt.Sprintf(`{"title":"Manual fixture","description":"Inspect local behavior","base_sha":%q}`, strings.Repeat("A", 40))
	assertCode(mutation("workspace/projects/"+foreignProject+"/tasks", manualBody, "foreign-manual"), 404)
	privateLink := func(id string) string {
		return fmt.Sprintf(`{"project_id":%q,"repository_id":702,"read_installation_id":91}`, id)
	}
	assertCode(mutation("onboarding/repository", privateLink(foreignProject), "private-foreign"), 403)
	if fake.readMints != 0 {
		t.Fatal("cross-project link requested a GitHub read grant")
	}
	privateProject := extractID(mutation("onboarding/projects", fmt.Sprintf(`{"org_id":%q,"name":"Private fixture"}`, org), "create-private-project"))
	assertCode(mutation("onboarding/repository", privateLink(privateProject), "private-link"), 200)
	publishBody := `{"installation_id":92}`
	publishPath := "workspace/projects/" + privateProject + "/publish-grant"
	assertCode(perform("POST", "/v1/ui/"+publishPath, publishBody, "", "no-csrf", owner), 403)
	assertCode(mutation("workspace/projects/"+foreignProject+"/publish-grant", publishBody, "foreign-publish"), 403)
	assertCode(mutation(publishPath, `{"installation_id":91}`, "read-only-grant"), 400)
	if fake.publishMints != 0 {
		t.Fatal("unauthorized publish grant contacted GitHub")
	}
	assertCode(mutation("workspace/projects/"+project+"/publish-grant", publishBody, "wrong-project-publish"), 503)
	for _, failure := range []string{"revoked", "expired", "overbroad", "wrong-repo", "read-only"} {
		fake.publishFailure = failure
		assertCode(mutation(publishPath, publishBody, "private-publish"), 503)
	}
	fake.publishFailure = ""
	var savedGrants int64
	if err := db.Table("github_publish_grants").Count(&savedGrants).Error; err != nil || savedGrants != 0 {
		t.Fatal("failed verification persisted a publish grant", savedGrants, err)
	}
	assertCode(mutation(publishPath, publishBody, "private-publish"), 200)
	assertCode(mutation(publishPath, publishBody, "private-publish"), 200)
	if err := db.Table("github_publish_grants").Where("project_id=? AND installation_id=?", privateProject, 92).Count(&savedGrants).Error; err != nil || savedGrants != 1 {
		t.Fatal("expected one grant bound to the private project", savedGrants, err)
	}
	for _, table := range []string{"approvals", "publication_operations"} {
		var effects int64
		if err := db.Table(table).Count(&effects).Error; err != nil || effects != 0 {
			t.Fatalf("grant verification changed %s: %d, %v", table, effects, err)
		}
	}
	workspace := perform("GET", "/v1/ui/onboarding", "", "", "", owner)
	assertCode(workspace, 200)
	var workspaceStatus struct {
		postgres.Onboarding
		PublishAppConfigured bool `json:"publish_app_configured"`
	}
	if err := json.Unmarshal(workspace.Body.Bytes(), &workspaceStatus); err != nil || !workspaceStatus.PublishAppConfigured || len(workspaceStatus.Projects) == 0 {
		t.Fatal("expected publish app status", err)
	}
	for _, row := range workspaceStatus.Projects {
		if row.PublishGrantConfigured != (row.ID == privateProject) {
			t.Fatal("publish grant status leaked to another project")
		}
	}
	if strings.Contains(workspace.Body.String(), "installation_id") || strings.Contains(workspace.Body.String(), "offline-publish-") {
		t.Fatal("publish credentials or installation metadata returned to the browser")
	}

	sourcesPath := "workspace/projects/" + project + "/task-sources"
	privateSourcesPath := "workspace/projects/" + privateProject + "/task-sources"
	jiraBody := fmt.Sprintf(`{"cloud_id":%q,"jira_project_id":10001}`, fixtureCloudID)
	assertCode(mutation("workspace/projects/"+foreignProject+"/task-sources/jira", jiraBody, "cross-project-source"), 403)
	assertCode(perform("POST", "/v1/ui/"+sourcesPath+"/jira", jiraBody, "", "source-no-csrf", owner), 403)
	assertCode(mutation(sourcesPath+"/jira", strings.Replace(jiraBody, fixtureCloudID, "77777777-7777-4777-8777-777777777777", 1), "unknown-cloud"), 503)
	if fake.jiraRequests != 0 {
		t.Fatal("Jira contacted for unauthorized project, request or site")
	}
	assertCode(mutation(sourcesPath+"/github", `{"repository_id":702}`, "wrong-repo-source"), 400)
	assertCode(mutation(sourcesPath+"/github", "{}", "github-source"), 200)
	assertCode(mutation(privateSourcesPath+"/github", "{}", "private-github-source"), 200)
	for _, failure := range []string{"wrong-project", "revoked", "issues-denied"} {
		fake.jiraFailure = failure
		assertCode(mutation(sourcesPath+"/jira", jiraBody, "jira-source"), 503)
	}
	fake.jiraFailure = ""
	assertCode(mutation(sourcesPath+"/jira", jiraBody, "jira-source"), 200)
	assertCode(mutation(sourcesPath+"/jira", jiraBody, "jira-source"), 200)
	assertCode(mutation(sourcesPath+"/jira", strings.Replace(jiraBody, "10001", "10002", 1), "jira-source"), 503)
	fake.issuesFailure, fake.jiraFailure = true, "revoked"
	assertCode(mutation(sourcesPath+"/github/check", "{}", ""), 200)
	assertCode(mutation(sourcesPath+"/jira/check", "{}", ""), 200)
	sourceStatus := perform("GET", "/v1/ui/"+sourcesPath, "", "", "", owner)
	assertCode(sourceStatus, 200)
	var connectionStatus struct {
		Connections []postgres.TaskSourceConnection `json:"connections"`
	}
	if err := json.Unmarshal(sourceStatus.Body.Bytes(), &connectionStatus); err != nil || len(connectionStatus.Connections) != 2 {
		t.Fatal("expected project-scoped source status", err)
	}
	for _, row := range connectionStatus.Connections {
		if row.Available || row.CheckedAt.IsZero() {
			t.Fatal("failed checks must be visible", row)
		}
	}
	if strings.Contains(sourceStatus.Body.String(), "offline-jira-token") || strings.Contains(sourceStatus.Body.String(), "fixture@example.test") {
		t.Fatal("Jira credentials leaked to browser")
	}
	fake.issuesFailure, fake.jiraFailure = false, ""
	assertCode(mutation(sourcesPath+"/jira/check", "{}", ""), 200)
	assertCode(mutation(sourcesPath+"/github/check", "{}", ""), 200)
	if row, err := store.TaskSourceConnection(t.Context(), project, "jira"); err != nil || !row.Available || row.ExternalID != 10001 {
		t.Fatal("expected original Jira target to recover", row, err)
	}
	if rows, err := store.TaskSourceConnections(t.Context(), privateProject, current.UserID); err != nil || len(rows) != 1 || rows[0].ExternalID != 702 {
		t.Fatal("source connection leaked across projects", rows, err)
	}

	privatePath := "workspace/projects/" + privateProject + "/tasks"
	for _, failure := range []string{"revoked", "expired", "write", "wrong-repo"} {
		fake.readFailure = failure
		assertCode(mutation(privatePath, manualBody, "private-manual"), 503)
	}
	fake.readFailure = ""
	var privateTasks int64
	if err := db.Table("tasks").Where("project_id=?", privateProject).Count(&privateTasks).Error; err != nil || privateTasks != 0 {
		t.Fatal("invalid grants created a task", privateTasks, err)
	}
	assertCode(mutation(privatePath, manualBody, "private-manual"), 202)
	if err := db.Exec("INSERT INTO membership_revocations(project_id,user_id) VALUES(?,?)", privateProject, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	before := fake.readMints
	assertCode(mutation(privatePath, manualBody, "private-cross-project"), 404)
	if fake.readMints != before {
		t.Fatal("cross-project intake requested a GitHub read grant")
	}

	if err := db.Exec("INSERT INTO organization_members(org_id,user_id,role) VALUES(?,?,'admin');", foreignOrg, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO project_members VALUES(?,?,'project_lead')", foreignProject, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(mutation("onboarding/repository", fmt.Sprintf(`{"project_id":%q,"repository_id":701}`, foreignProject), "legacy-link"), 200)
	var legacy struct{ RepoExternalID, TargetBranch string }
	if err := db.Table("projects").Where("id=?", foreignProject).Take(&legacy).Error; err != nil || legacy.RepoExternalID != "fixture/public" || legacy.TargetBranch != "legacy-main" {
		t.Fatal("legacy project was retargeted")
	}
	// Existing signed ingress + owner browser session -> explicit one-task conversion.
	source := incomingSource("github")
	source.ProjectID = project
	source.OwnerID = current.UserID
	source.ContainerID = "701"
	incoming := postgres.Incoming{DB: db}
	if err := incoming.RegisterSource(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	ingress, err := NewIngress(incoming, []inbox.Source{source})
	if err != nil {
		t.Fatal(err)
	}
	raw := bytes.ReplaceAll(githubIncoming("Owner signed request", "2026-12-28T12:00:00Z"), []byte(`"id":123,"full_name":"fixture/repo"`), []byte(`"id":701,"full_name":"fixture/public"`))
	r := httptest.NewRequest("POST", "/webhooks/github/"+source.ID, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-GitHub-Event", "issues")
	r.Header.Set("X-GitHub-Delivery", "owner-offline")
	r.Header.Set("X-Hub-Signature-256", signIncoming(raw, source.Secret))
	w := httptest.NewRecorder()
	ingress.ServeHTTP(w, r)
	assertCode(w, 202)
	result := perform("GET", "/v1/ui/inbox", "", "", "", owner)
	assertCode(result, 200)
	var items struct {
		Items []inbox.Item `json:"items"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &items); err != nil || len(items.Items) != 1 {
		t.Fatal("signed Inbox missing")
	}
	item := items.Items[0]
	taskBody := fmt.Sprintf(`{"accepted_revision":%q,"base_sha":%q}`, item.Revision, strings.Repeat("b", 40))
	taskPath := "inbox/" + item.ID + "/tasks"
	first := mutation(taskPath, taskBody, "owner-task")
	assertCode(first, 202)
	second := mutation(taskPath, taskBody, "owner-task")
	assertCode(second, 202)
	if !bytes.Equal(first.Body.Bytes(), second.Body.Bytes()) {
		t.Fatal("task replay changed receipt")
	}
	var count int64
	if err := db.Table("tasks").Count(&count).Error; err != nil || count != 2 {
		t.Fatal("duplicate task or unsolicited dispatch")
	}
	manualPath := "workspace/projects/" + project + "/tasks"
	assertCode(perform("POST", "/v1/ui/"+manualPath, manualBody, "", "manual", owner), 403)
	assertCode(mutation(manualPath, manualBody, ""), 400)
	assertCode(mutation(manualPath, strings.Replace(manualBody, "{", `{"runtime":"opencode",`, 1), "manual"), 400)
	assertCode(mutation(manualPath, strings.Replace(manualBody, strings.Repeat("A", 40), strings.Repeat("d", 40), 1), "manual"), 422)
	manual := mutation(manualPath, manualBody, "manual")
	assertCode(manual, 202)
	manualReplay := mutation(manualPath, manualBody, "manual")
	assertCode(manualReplay, 202)
	if !bytes.Equal(manual.Body.Bytes(), manualReplay.Body.Bytes()) {
		t.Fatal("manual task replay changed receipt")
	}
	assertCode(mutation(manualPath, strings.Replace(manualBody, "Manual fixture", "Changed title", 1), "manual"), 409)
	if err := db.Table("tasks").Where("project_id=? AND source='manual' AND request_key='owner-ui/manual/manual'", project).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("manual intake must create exactly one task in the requested project", err)
	}
	var credential []byte
	if err := db.Table("owner_github_credentials").Select("token").Row().Scan(&credential); err != nil || bytes.Contains(credential, []byte("offline-owner-token")) {
		t.Fatal("provider credential not encrypted")
	}
	assertCode(perform("GET", "/v1/ui/onboarding", "", "", "", owner), 200)
	// Replays must still satisfy current authorization, not only match an old receipt.
	if err := db.Exec("UPDATE organization_members SET role='member' WHERE org_id=? AND user_id=?", org, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(mutation("onboarding/projects", projectBody, "create-project"), 403)
	if err := db.Exec("UPDATE organization_members SET role='admin' WHERE org_id=? AND user_id=?", org, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE project_members SET role='viewer' WHERE project_id=? AND user_id=?", project, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(mutation("onboarding/repository", linkBody, "public-link"), 403)
	assertCode(mutation(manualPath, manualBody, "manual"), 404)
	if err := db.Exec("UPDATE project_members SET role='project_lead' WHERE project_id=? AND user_id=?", project, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	var budget int64
	if err := db.Table("quota_accounts").Select("limit_units").Where("project_id=? AND user_id=?", project, current.UserID).Row().Scan(&budget); err != nil || budget != 0 {
		t.Fatal("onboarding granted a dispatch budget")
	}
	budgetPath := "workspace/projects/" + project + "/dispatch-budget"
	assertCode(perform("POST", "/v1/ui/"+budgetPath, `{"limit_units":3}`, "", "budget-no-csrf", owner), 403)
	assertCode(mutation("workspace/projects/"+privateProject+"/dispatch-budget", `{"limit_units":3}`, "other-project-budget"), 403)
	assertCode(mutation(budgetPath, `{"limit_units":3}`, "budget"), 200)
	assertCode(mutation(budgetPath, `{"limit_units":3}`, "budget"), 200)
	assertCode(mutation(budgetPath, `{"limit_units":5}`, "budget"), 409)
	usage, err := (postgres.Team{DB: db}).Usage(t.Context(), project, current.UserID)
	if err != nil || usage.LimitUnits != 3 {
		t.Fatal("owner budget not persisted", usage, err)
	}
	reservation, err := (postgres.Team{DB: db}).Reserve(t.Context(), project, current.UserID, "budget-fixture", 2)
	if err != nil {
		t.Fatal(err)
	}
	assertCode(mutation(budgetPath, `{"limit_units":1}`, "budget-below-reserved"), 409)
	if err := (postgres.Team{DB: db}).Settle(t.Context(), project, current.UserID, reservation.ID, 0); err != nil {
		t.Fatal(err)
	}
	assertCode(mutation(budgetPath, `{"limit_units":0}`, "budget-clear"), 200)

	var recoveryTarget struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(manual.Body.Bytes(), &recoveryTarget); err != nil || recoveryTarget.RunID == "" {
		t.Fatal("manual receipt missing run ID", err)
	}
	recoveryPath := "workspace/projects/" + project + "/runs/" + recoveryTarget.RunID + "/recovery"
	const cancelRecovery = `{"action":"cancel","expected_version":0}`
	assertCode(perform("POST", "/v1/ui/"+recoveryPath, cancelRecovery, "", "recovery-no-csrf", owner), 403)
	assertCode(mutation("workspace/projects/"+privateProject+"/runs/"+recoveryTarget.RunID+"/recovery", cancelRecovery, "recovery-other-project"), 403)
	assertCode(mutation(recoveryPath, `{"action":"cancel"}`, "recovery-missing-version"), 400)
	assertCode(mutation(recoveryPath, cancelRecovery, "recovery-active"), 409)
	if err := db.Exec("UPDATE runs SET state='NEEDS_HUMAN' WHERE id=?", recoveryTarget.RunID).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(mutation(recoveryPath, cancelRecovery, "recovery-cancel"), 200)
	assertCode(mutation(recoveryPath, cancelRecovery, "recovery-cancel"), 200)
	assertCode(mutation(recoveryPath, `{"action":"retry","expected_version":0}`, "recovery-cancel"), 409)

	syncPath := "workspace/projects/" + project + "/task-sources/github/sync"
	assertCode(perform("POST", "/v1/ui/"+syncPath, `{"run":true}`, "", "", owner), 403)
	assertCode(mutation(privateSourcesPath+"/github/sync", `{"run":true}`, ""), 403)
	assertCode(mutation(syncPath, `{"run":true}`, ""), 202)
	assertCode(mutation(syncPath, `{"run":true}`, ""), 202)
	testTaskSourceSyncResume(t, db, dsn, store, project, current.UserID, source.ID)

	if err := db.Exec("UPDATE owner_github_credentials SET expires_at=clock_timestamp()-interval '1 second'").Error; err != nil {
		t.Fatal(err)
	}
	assertCode(perform("GET", "/v1/ui/onboarding/repositories", "", "", "", owner), 401)
	// Role downgrade and revocation take effect on existing sessions.
	if err := db.Exec("UPDATE project_members SET role='viewer' WHERE project_id=? AND user_id=?", project, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(perform("GET", "/v1/ui/session", "", "", "", owner), 401)
	if err := db.Exec("UPDATE project_members SET role='project_lead' WHERE project_id=? AND user_id=?", project, current.UserID).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(mutation("auth/logout", `{}`, ""), 200)
	assertCode(perform("GET", "/v1/ui/onboarding", "", "", "", owner), 401)
	if err := db.Exec("UPDATE owner_ui_sessions SET expires_at=clock_timestamp()-interval '1 second' WHERE digest=?", inbox.Digest([]byte(newOwner.Value))).Error; err != nil {
		t.Fatal(err)
	}
	assertCode(perform("GET", "/v1/ui/onboarding", "", "", "", newOwner), 401)
	if os.Getenv("GITHUB_UI_BROWSER_TEST") == "1" {
		root, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		command := exec.CommandContext(t.Context(), "npm", "exec", "--", "playwright", "test", "--config=playwright.onboarding.config.ts")
		command.Dir = filepath.Join(root, "web")
		command.Env = append(os.Environ(), "GITHUB_UI_BASE_URL="+server.URL)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("offline browser failed: %v\n%s", err, output)
		}
		t.Log(string(output))
	}
}
