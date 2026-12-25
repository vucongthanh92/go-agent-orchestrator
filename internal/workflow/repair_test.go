package workflow

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type sequenceRunner struct {
	calls     int
	unchanged bool
}

func (s *sequenceRunner) run(_ context.Context, dir string) error {
	s.calls++
	source := candidate
	if s.calls == 1 || s.unchanged {
		source += "\n// first attempt\n"
	}
	return os.WriteFile(filepath.Join(dir, "credit.go"), []byte(source), 0600)
}

func TestReviewRepairReverifiesCandidate(t *testing.T) {
	for _, tc := range []struct {
		name          string
		unchanged     bool
		limit         int
		state, reason string
	}{
		{"repair", false, 2, "READY_FOR_PR", ""},
		{"unchanged candidate", true, 2, "NEEDS_HUMAN", "REPEATED_FAILURE"},
		{"budget", false, 0, "NEEDS_HUMAN", "REPAIR_LIMIT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &sequenceRunner{unchanged: tc.unchanged}
			report := runWithRepairs(t.Context(), runner, approvalDigest(fixtureFiles(base)), func(head string) ReviewResult {
				if head == manifest(fixtureFiles(candidate)) {
					return ReviewResult{Verdict: "PASS"}
				}
				return ReviewResult{Verdict: "CHANGES_REQUIRED", Findings: []Finding{{Severity: "low", Path: "credit.go", Summary: "Remove temporary comment"}}}
			}, false, tc.limit)
			if report.State != tc.state || report.Reason != tc.reason {
				t.Fatalf("unexpected report %+v", report)
			}
			if tc.state == "READY_FOR_PR" && (report.Repairs != 1 || len(report.Checks) != 3) {
				t.Fatalf("repair did not reverify %+v", report)
			}
			if runner.calls > 1+tc.limit {
				t.Fatal("repair cap exceeded")
			}
		})
	}
}
