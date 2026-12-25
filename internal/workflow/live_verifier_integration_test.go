//go:build darwin || linux

package workflow

import (
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestLiveSandboxVerifier(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("opt in with locally built digest-pinned verifier image")
	}
	binary, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	m, err := sandbox.New(root, binary, image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	v := SandboxVerifier{Manager: m}
	for _, tc := range []struct {
		name, source     string
		pass, regression bool
	}{{"base", base, false, true}, {"candidate", candidate, true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := v.Check(t.Context(), tc.name, tc.source)
			if err != nil || !r.Stopped || r.Passed != tc.pass || r.Regression != tc.regression {
				t.Fatalf("check=%+v error=%v", r, err)
			}
		})
	}
}

func TestLiveRoleFlowWithIndependentSandbox(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("explicit local verifier image required")
	}
	binary, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	m, err := sandbox.New(t.TempDir()+"/journal", binary, image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	g := &queuedGenerator{outputs: []string{`{"summary":"Deduplicate","scope":["credit.go"]}`, `{"summary":"Frozen coverage","assertions":["duplicate","distinct"]}`, string(mustJSON(LiveCandidate{Source: candidate})), `{"verdict":"approved","findings":[]}`}}
	w := testLiveWorkflow(g, SandboxVerifier{Manager: m})
	b, err := w.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Explicit synthetic approvals in this integration test have no DB authority.
	b, err = w.Tests(t.Context(), b, b.PlanDigest)
	if err != nil {
		t.Fatal(err)
	}
	b, err = w.Implement(t.Context(), b, b.TestsDigest)
	if err != nil || !b.Verified {
		t.Fatal("sandbox role flow failed", err)
	}
}
