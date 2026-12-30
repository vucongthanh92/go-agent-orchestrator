//go:build darwin || linux

package acceptance

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
)

type approvals struct {
	plan, bundle    string
	calls, revokeAt int
}

func (a *approvals) CheckBaseApprovals(_ context.Context, _, _, _, _, _, plan, bundle string) error {
	a.calls++
	if plan != a.plan || bundle != a.bundle || a.calls == a.revokeAt {
		return checkout.ErrNotReady
	}
	return nil
}

func fixture(t *testing.T, code, image string) (Binding, execution.Profile, checkout.Workspace) {
	t.Helper()
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	tarball := tar.NewWriter(gz)
	entries := []checkout.Entry{}
	for name, body := range map[string]string{"go.mod": "module example.com/subject\n\ngo 1.22\n", "total.go": code} {
		h := sha1.New()
		fmt.Fprintf(h, "blob %d\x00%s", len(body), body)
		entries = append(entries, checkout.Entry{Path: name, Mode: "100644", SHA: fmt.Sprintf("%x", h.Sum(nil)), Size: int64(len(body))})
		if err := tarball.WriteHeader(&tar.Header{Name: "base/" + name, Mode: 0600, Size: int64(len(body))}); err != nil {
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
	sha := strings.Repeat("a", 40)
	tree, err := checkout.CheckTree(checkout.Request{RepositoryID: 1, CommitSHA: sha, MaxFiles: 5, MaxBytes: 1 << 20}, strings.Repeat("b", 40), entries)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := tree.Unpack(compressed.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	settings := execution.Default()
	settings.GoVersion = strings.TrimPrefix(runtime.Version(), "go")
	settings.VerifierImage = image
	settings.Checks = [][]string{{"go", "test", "./..."}}
	profile, err := execution.New(1, "main", settings)
	if err != nil {
		t.Fatal(err)
	}
	return Binding{ProjectID: "project", RunID: "run", BaseSHA: sha, WorkspaceDigest: workspace.Digest, PolicyDigest: strings.Repeat("c", 64)}, profile, workspace
}

func planFixture() Plan {
	return Plan{Summary: "Count one credit per unique ID", TestPaths: []string{"regression_test.go"}, Regression: goverify.Regression{Package: ".", Test: "TestUniqueCredit", File: "regression_test.go", Reason: "duplicate credit"}}
}

const testFixture = `package subject
import "testing"
func TestUniqueCredit(t *testing.T) {
	if Total([]string{"A","A"}) != 100 {
		t.Fatalf("GAO_REGRESSION: duplicate credit")
	}
}
`

func TestFreezeBindsInputs(t *testing.T) {
	b, p, w := fixture(t, "package subject\n", "")
	plan := planFixture()
	files := map[string][]byte{"regression_test.go": []byte(testFixture)}
	f, err := Freeze(b, p, w, plan, files)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := FreezePlan(b, p, w, plan)
	if err != nil || planned != f.PlanDigest() {
		t.Fatal("plan changed after bundle creation", err)
	}
	files["regression_test.go"][0] = 'X'
	changed, err := Freeze(b, p, w, plan, files)
	if err != nil || changed.BundleDigest() == f.BundleDigest() || f.files["regression_test.go"][0] == 'X' {
		t.Fatal("bundle was not frozen", err)
	}
	plan.Regression.Reason = "different failure"
	revised, err := Freeze(b, p, w, plan, files)
	if err != nil || revised.PlanDigest() == f.PlanDigest() {
		t.Fatal("probe was not bound to plan", err)
	}
	denied := &approvals{plan: f.PlanDigest(), bundle: changed.BundleDigest()}
	if got, err := (Service{Approvals: denied}).ProveBase(t.Context(), f, p, w); !errors.Is(err, checkout.ErrNotReady) || got.Proven {
		t.Fatal("stale owner approval accepted", got, err)
	}
	f.files["regression_test.go"][0] = 'X'
	if _, err := (Service{Approvals: denied}).ProveBase(t.Context(), f, p, w); !errors.Is(err, ErrProposal) {
		t.Fatal("altered frozen bundle accepted", err)
	}
}

func TestDockerBaseRegression(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires a locally pinned Go verifier image")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	const broken = "package subject\nfunc Total(ids []string) int { return len(ids)*100 }\n"
	const fixed = "package subject\nfunc Total(ids []string) int { return 100 }\n"
	for _, tc := range []struct {
		name, base, test string
		want             error
		revoke           int
	}{
		{"intended_failure", broken, testFixture, nil, 0},
		{"green_base", fixed, testFixture, ErrRegression, 0},
		{"wrong_assertion", broken, strings.Replace(testFixture, "duplicate credit", "unrelated error", 1), ErrRegression, 0},
		{"compile_failure", broken, strings.Replace(testFixture, "Total(", "Unknown(", 1), ErrRegression, 0},
		{"failing_baseline", "package subject\nvar invalid = missing\n", testFixture, ErrBaseline, 0},
		{"approval_revoked_during_proof", broken, testFixture, checkout.ErrNotReady, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, p, w := fixture(t, tc.base, image)
			f, err := Freeze(b, p, w, planFixture(), map[string][]byte{"regression_test.go": []byte(tc.test)})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			s := Service{Approvals: &approvals{plan: f.PlanDigest(), bundle: f.BundleDigest(), revokeAt: tc.revoke},
				Preparer: goverify.Preparer{GoBinary: filepath.Join(runtime.GOROOT(), "bin", "go")},
				Verifier: goverify.Verifier{JournalDir: dir, DockerBinary: docker}}
			result, err := s.ProveBase(t.Context(), f, p, w)
			if !errors.Is(err, tc.want) || result.Proven != (tc.want == nil) {
				t.Fatalf("expected %v, got %v, evidence %+v", tc.want, err, result)
			}
		})
	}
}
