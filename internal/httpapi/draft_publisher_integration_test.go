//go:build darwin || linux

package httpapi

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/acceptance"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/draftpublish"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/store/postgres"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/task"
)

const draftRepo = "fixture/draft-proof"
const draftURL = "https://github.com/" + draftRepo + "/pull/12"

var draftBase = strings.Repeat("a", 40)
var draftTree = strings.Repeat("b", 40)
var draftCommit = strings.Repeat("d", 40)

type draftFixtureDeveloper struct{}

func (draftFixtureDeveloper) Propose(context.Context, acceptance.CandidateInput, string) (acceptance.Development, error) {
	return acceptance.Development{Stopped: true, Edits: []acceptance.Edit{
		{Path: "total.go", Contents: []byte("package subject\nfunc Total(ids []string) int { return unique(ids)*100 }\n")},
		{Path: "unique.go", Contents: []byte("package subject\nfunc unique(ids []string) int { m:=map[string]bool{};for _,id:=range ids {m[id]=true};return len(m) }\n")},
		{Path: "obsolete.txt", Delete: true},
	}}, nil
}

type draftFixtureReviewer struct{}

func (draftFixtureReviewer) Review(_ context.Context, input acceptance.CandidateInput) (acceptance.Review, error) {
	return acceptance.Review{Approved: true, CandidateDigest: input.Digest()}, nil
}

type draftRemote struct {
	branch, base, head                                      string
	writes, branchWrites, pullWrites, mints                 int
	hasRef, hasPull, hidePull, denyGrant, lostRef, lostPull bool
}

func (f *draftRemote) RoundTrip(r *http.Request) (*http.Response, error) {
	status := http.StatusOK
	var body any
	path := r.URL.Path
	root := "/repos/" + draftRepo
	if r.URL.Host != "api.github.com" {
		return nil, errors.New("unexpected host")
	}
	if path == "/app/installations/91/access_tokens" && r.Method == "POST" {
		f.mints++
		var input struct {
			IDs         []int64 `json:"repository_ids"`
			Permissions map[string]string
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.IDs) != 1 || input.IDs[0] != 701 || len(input.Permissions) != 2 ||
			input.Permissions["contents"] != "write" || input.Permissions["pull_requests"] != "write" {
			return nil, errors.New("expected repository-bound write request")
		}
		status = http.StatusCreated
		body = map[string]any{"token": "synthetic-publish-token", "expires_at": time.Now().Add(time.Hour), "permissions": input.Permissions}
		if f.denyGrant {
			status = http.StatusForbidden
		}
	} else {
		if r.Header.Get("Authorization") != "Bearer synthetic-publish-token" {
			return nil, errors.New("expected publish credential")
		}
		if r.Method == "POST" {
			f.writes++
			status = http.StatusCreated
		}
		switch {
		case path == "/installation/repositories" && r.Method == "GET":
			body = map[string]any{"total_count": 1, "repositories": []map[string]any{{"id": 701, "full_name": draftRepo, "html_url": "https://github.com/" + draftRepo, "default_branch": "main"}}}
		case path == root+"/commits/main" && r.Method == "GET":
			body = map[string]any{"sha": f.base, "commit": map[string]any{"tree": map[string]string{"sha": draftTree}}}
		case path == root+"/git/blobs" && r.Method == "POST":
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["encoding"] != "base64" {
				return nil, errors.New("expected binary-safe blob")
			}
			data, err := base64.StdEncoding.DecodeString(input["content"])
			if err != nil {
				return nil, err
			}
			h := sha1.New()
			fmt.Fprintf(h, "blob %d\x00", len(data))
			h.Write(data)
			body = map[string]string{"sha": fmt.Sprintf("%x", h.Sum(nil))}
		case path == root+"/git/trees" && r.Method == "POST":
			var input struct {
				Base string `json:"base_tree"`
				Tree []map[string]any
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Base != draftTree || len(input.Tree) != 3 ||
				input.Tree[0]["path"] != "obsolete.txt" || input.Tree[0]["sha"] != nil ||
				input.Tree[1]["path"] != "total.go" || input.Tree[1]["sha"] == nil ||
				input.Tree[2]["path"] != "unique.go" || input.Tree[2]["sha"] == nil {
				return nil, errors.New("unexpected candidate tree")
			}
			body = map[string]string{"sha": strings.Repeat("c", 40)}
		case path == root+"/git/commits" && r.Method == "POST":
			var input struct {
				Tree    string
				Parents []string
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Tree != strings.Repeat("c", 40) || len(input.Parents) != 1 || input.Parents[0] != draftBase {
				return nil, errors.New("unexpected commit parent or tree")
			}
			body = map[string]string{"sha": draftCommit}
		case path == root+"/git/matching-refs/heads/"+f.branch && r.Method == "GET":
			body = []any{}
			if f.hasRef {
				body = []any{f.ref()}
			}
		case path == root+"/git/refs" && r.Method == "POST":
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["ref"] != "refs/heads/"+f.branch || input["sha"] != draftCommit || f.hasRef {
				return nil, errors.New("unexpected or duplicate branch")
			}
			f.branchWrites++
			f.hasRef = true
			if f.lostRef {
				return nil, errors.New("simulated lost branch response")
			}
			body = f.ref()
		case path == root+"/pulls" && r.Method == "GET":
			if r.URL.Query().Get("head") != "fixture:"+f.branch || r.URL.Query().Get("base") != "main" || r.URL.Query().Get("state") != "all" {
				return nil, errors.New("unscoped reconciliation")
			}
			body = []any{}
			if f.hasPull && !f.hidePull {
				body = []any{f.pull()}
			}
		case path == root+"/pulls" && r.Method == "POST":
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["head"] != f.branch || input["base"] != "main" || input["draft"] != true || !f.hasRef || f.hasPull {
				return nil, errors.New("unexpected or duplicate draft")
			}
			f.hasPull = true
			f.pullWrites++
			if f.lostPull {
				return nil, errors.New("simulated lost draft response")
			}
			body = f.pull()
		default:
			return nil, fmt.Errorf("unexpected fixture call %s %s", r.Method, path)
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
}
func (f *draftRemote) ref() map[string]any {
	return map[string]any{"ref": "refs/heads/" + f.branch, "object": map[string]string{"sha": draftCommit}}
}
func (f *draftRemote) pull() map[string]any {
	end := func(ref, sha string) any {
		return map[string]any{"ref": ref, "sha": sha, "repo": map[string]int64{"id": 701}}
	}
	return map[string]any{"number": 12, "html_url": draftURL, "draft": true, "state": "open", "head": end(f.branch, f.head), "base": end("main", f.base)}
}

func TestDraftPublisher(t *testing.T) {
	dsn, image := os.Getenv("DRAFT_PUBLISH_TEST_DATABASE_URL"), os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if dsn == "" {
		t.Skip("requires a migrated agent_orchestrator_test_draft_* schema")
	}
	if image == "" {
		t.Skip("set GAO_VERIFIER_TEST_IMAGE to a local verifier image ID")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, closeDB, err := postgres.Open(ctx, dsn)
	must(err)
	defer closeDB()
	var schema string
	must(db.Raw("SELECT current_schema()").Row().Scan(&schema))
	if !strings.HasPrefix(schema, "agent_orchestrator_test_draft_") {
		t.Fatal("unexpected schema")
	}
	vault, err := auth.NewVault(bytes.Repeat([]byte{16}, 32))
	must(err)
	store := postgres.GitHubOwner{DB: db, Vault: vault}
	setup, err := store.IssueSetup(ctx, "")
	must(err)
	start, err := store.Start(ctx, setup)
	must(err)
	flow, err := store.Consume(ctx, start.State, start.Browser)
	must(err)
	session, err := store.Finish(ctx, flow, gh.LoginGrant{Identity: gh.Identity{ID: 123, Login: "fixture-owner"}, Token: "synthetic-read-token"})
	must(err)
	user := session.UserID
	org, err := store.CreateOrganization(ctx, user, "org", "Fixture")
	must(err)
	project, err := store.CreateProject(ctx, user, "project", org, "Draft fixture")
	must(err)
	_, err = store.LinkRepository(ctx, user, "repo", project, gh.PublicRepository{ID: 701, FullName: draftRepo, HTMLURL: "https://github.com/" + draftRepo, DefaultBranch: "main"}, 0)
	must(err)
	settings := execution.Default()
	settings.GoVersion = strings.TrimPrefix(runtime.Version(), "go")
	settings.VerifierImage = image
	settings.Checks = [][]string{{"go", "test", "./..."}}
	must(store.SaveExecutionProfile(ctx, project, user, "profile", 1, settings))
	profile, err := execution.New(701, "main", settings)
	must(err)
	tasks := postgres.Tasks{DB: db, TeamAccess: true}
	receipt, err := tasks.Create(ctx, project, user, "task", task.Intake{Title: "Draft fixture", Description: "Synthetic candidate", BaseSHA: draftBase})
	must(err)
	run := receipt.RunID
	source, err := store.CheckoutSource(ctx, project, run)
	must(err)
	base := draftCheckout(t)
	binding := acceptance.Binding{ProjectID: project, RunID: run, BaseSHA: draftBase, WorkspaceDigest: base.Digest, PolicyDigest: source.PolicyDigest}
	plan := acceptance.Plan{Summary: "Count distinct IDs", ChangePaths: []string{"total.go", "unique.go", "obsolete.txt"}, TestPaths: []string{"regression_test.go"},
		Regression: goverify.Regression{Package: ".", Test: "TestUniqueCredit", File: "regression_test.go", Reason: "duplicate credit"}}
	frozen, err := acceptance.Freeze(binding, profile, base, plan, map[string][]byte{"regression_test.go": []byte("package subject\nimport \"testing\"\nfunc TestUniqueCredit(t *testing.T) { if Total([]string{\"a\",\"a\"})!=100 { t.Fatal(\"GAO_REGRESSION: duplicate credit\") } }\n")})
	must(err)
	approval := task.Approval{Decision: "approved", BaseSHA: draftBase, PlanDigest: frozen.PlanDigest(), TestsDigest: frozen.BundleDigest(), PolicyDigest: source.PolicyDigest}
	approve := func(kind string) {
		t.Helper()
		state, err := tasks.RunStatus(ctx, project, user, run)
		must(err)
		approval.Kind, approval.ExpectedVersion = kind, state.StateVersion
		_, err = tasks.Approve(ctx, project, user, run, approval)
		must(err)
	}
	must(db.Exec("UPDATE runs SET state='WAITING_PLAN_APPROVAL',plan_digest=? WHERE id=?", frozen.PlanDigest(), run).Error)
	approve("plan")
	must(db.Exec("UPDATE runs SET state='WAITING_TEST_APPROVAL',tests_digest=? WHERE id=?", frozen.BundleDigest(), run).Error)
	approve("tests")
	docker, err := exec.LookPath("docker")
	must(err)
	dir := t.TempDir()
	must(os.Chmod(dir, 0700))
	verify := acceptance.Service{Approvals: store, Preparer: goverify.Preparer{GoBinary: filepath.Join(runtime.GOROOT(), "bin", "go")},
		Verifier: goverify.Verifier{JournalDir: dir, DockerBinary: docker}}
	proof, err := verify.ProveBase(ctx, frozen, profile, base)
	must(err)
	candidate, evidence, err := verify.RunCandidate(ctx, frozen, profile, base, proof, draftFixtureDeveloper{}, draftFixtureReviewer{})
	must(err)
	tampered := evidence
	tampered.Review.Approved = false
	if _, err := frozen.DraftCandidate(base, candidate, tampered); err == nil {
		t.Fatal("accepted changed candidate evidence")
	}
	sealed, err := frozen.DraftCandidate(base, candidate, evidence)
	must(err)
	must(store.StageDraftCandidate(ctx, sealed))
	must(store.StageDraftCandidate(ctx, sealed))
	remote := &draftRemote{branch: "gao/run-" + run, base: draftBase, head: draftCommit, denyGrant: true, lostRef: true, lostPull: true}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	must(err)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	grant, err := gh.NewRepositoryPublishVerifier("synthetic-publish-app", pemKey, nil, remote)
	must(err)
	service := draftpublish.Service{Store: store, Grant: grant}
	if _, err := service.Publish(ctx, project, run); err == nil || remote.mints != 0 {
		t.Fatal("publication without owner approval")
	}
	approval.CandidateSHA = evidence.CandidateDigest
	approve("publish")
	if _, err := service.Publish(ctx, project, run); err == nil || remote.mints != 0 {
		t.Fatal("publication without stored grant")
	}
	repoBinding, err := store.ManualTaskRepository(ctx, project, user)
	must(err)
	must(store.SavePublishGrant(ctx, project, user, "grant", repoBinding, 91))
	if _, err := service.Publish(ctx, project, run); err == nil || remote.writes != 0 {
		t.Fatal("failed grant reached write API", err)
	}
	remote.denyGrant = false
	remote.base = strings.Repeat("f", 40)
	if _, err := service.Publish(ctx, project, run); !errors.Is(err, draftpublish.ErrConflict) || remote.writes != 0 {
		t.Fatal("moved base reached write API", err)
	}
	remote.base = draftBase
	if _, err := service.Publish(ctx, project, run); err == nil || remote.branchWrites != 1 || remote.pullWrites != 0 {
		t.Fatal("lost ref response was not simulated", err)
	}
	if _, err := service.Publish(ctx, project, run); !errors.Is(err, draftpublish.ErrUnconfirmed) || remote.pullWrites != 1 {
		t.Fatal("lost PR response was not simulated", err)
	}
	remote.hidePull = true
	if _, err := service.Publish(ctx, project, run); !errors.Is(err, draftpublish.ErrUnconfirmed) || remote.pullWrites != 1 {
		t.Fatal("ambiguous retry submitted another draft", err)
	}
	remote.hidePull = false
	reopened, closeAgain, err := postgres.Open(ctx, dsn)
	must(err)
	defer closeAgain()
	service.Store = postgres.GitHubOwner{DB: reopened}
	for range 2 {
		url, err := service.Publish(ctx, project, run)
		if err != nil || url != draftURL {
			t.Fatalf("draft reconciliation %q: %v", url, err)
		}
	}
	if remote.branchWrites != 1 || remote.pullWrites != 1 {
		t.Fatal("duplicate publication")
	}
	var events int64
	must(db.Table("audit_events").Where("run_id=? AND event_type='PR_CREATED'", run).Count(&events).Error)
	if events != 1 {
		t.Fatal("duplicate or missing completion audit", events)
	}
	remote.head = strings.Repeat("f", 40)
	if _, err := service.Publish(ctx, project, run); !errors.Is(err, draftpublish.ErrConflict) || remote.pullWrites != 1 {
		t.Fatal("changed head accepted", err)
	}
}

func draftCheckout(t *testing.T) checkout.Workspace {
	t.Helper()
	var raw bytes.Buffer
	gz := gzip.NewWriter(&raw)
	tarball := tar.NewWriter(gz)
	var entries []checkout.Entry
	for name, body := range map[string]string{"go.mod": "module example.com/subject\n\ngo 1.22\n", "total.go": "package subject\nfunc Total(ids []string) int { return len(ids)*100 }\n", "obsolete.txt": "remove me"} {
		h := sha1.New()
		fmt.Fprintf(h, "blob %d\x00%s", len(body), body)
		entries = append(entries, checkout.Entry{Path: name, Mode: "100644", SHA: fmt.Sprintf("%x", h.Sum(nil)), Size: int64(len(body))})
		if err := tarball.WriteHeader(&tar.Header{Name: "repo/" + name, Mode: 0600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarball.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarball.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	tree, err := checkout.CheckTree(checkout.Request{RepositoryID: 701, CommitSHA: draftBase, MaxFiles: 10, MaxBytes: 1 << 20}, draftTree, entries)
	if err != nil {
		t.Fatal(err)
	}
	w, err := tree.Unpack(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return w
}
