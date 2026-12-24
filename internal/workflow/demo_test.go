package workflow

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDemoStageRejectsSkippingGates(t *testing.T) {
	stage := awaitingApproval
	if stage.advance(ready) || stage != awaitingApproval {
		t.Fatal("accepted a transition that skipped verification")
	}
}

func TestWorkspaceScope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(string) error
	}{
		{"changed acceptance", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "credit_test.go"), []byte("package credit"), 0600)
		}},
		{"unexpected file", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "extra.go"), nil, 0600)
		}},
		{"external symlink", func(dir string) error {
			name := filepath.Join(dir, "credit.go")
			if err := os.Remove(name); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(t.TempDir(), "outside.go"), name)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, value := range fixtureFiles(base) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := inspect(dir); err != nil {
				t.Fatal(err)
			}
			if err := tc.change(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := inspect(dir); err == nil {
				t.Fatal("unexpectedly accepted modified workspace")
			}
		})
	}
}

func TestDemoGates(t *testing.T) {
	approval := approvalDigest(fixtureFiles(base))
	for _, tc := range []struct {
		name, approval, state, reason string
		timeout, review               bool
	}{
		{"missing approval", "", "NEEDS_HUMAN", "APPROVAL_REQUIRED", false, true},
		{"changed approval", approval + "x", "NEEDS_HUMAN", "APPROVAL_REQUIRED", false, true},
		{"review blocked", approval, "NEEDS_HUMAN", "REVIEW_BLOCKED", false, false},
		{"success", approval, "READY_FOR_PR", "", false, true},
		{"timeout", approval, "NEEDS_HUMAN", "TIMEOUT", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runDemo(t.Context(), fixtureRunner{timeout: tc.timeout}, tc.approval, func(string) bool { return tc.review }, tc.timeout)
			if got.State != tc.state || got.Reason != tc.reason {
				t.Fatalf("unexpected report: %+v", got)
			}
			if tc.timeout && (!got.Stopped || got.Candidate != got.Base || got.Repairs != 0 || len(got.Checks) != 1) {
				t.Fatalf("incorrect timeout evidence: %+v", got)
			}
			if tc.state == "READY_FOR_PR" {
				if len(got.Checks) != 2 || got.Checks[0].Outcome != "EXPECTED_REGRESSION" || got.Checks[1].Outcome != "PASS" ||
					got.Checks[0].Acceptance != got.Checks[1].Acceptance || got.Candidate == got.Base {
					t.Fatalf("incorrect verification evidence: %+v", got)
				}
			}
		})
	}
}
