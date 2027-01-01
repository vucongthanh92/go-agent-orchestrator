//go:build darwin || linux

package acceptance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex/offlinefixture"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

type attemptFunc func(agentruntime.Attempt) (agentruntime.Outcome, error)

func (f attemptFunc) Run(_ context.Context, a agentruntime.Attempt) (agentruntime.Outcome, error) {
	return f(a)
}

func TestRuntimeDeveloper(t *testing.T) {
	var attempts []agentruntime.Attempt
	stopped := true
	var failure error
	d := &RuntimeDeveloper{AttemptID: "run", Prompt: "Fix it.", Writable: []string{"total.go"}, Runner: attemptFunc(func(a agentruntime.Attempt) (agentruntime.Outcome, error) {
		attempts = append(attempts, a)
		return agentruntime.Outcome{Stop: agentruntime.Stop{Confirmed: stopped}, Changes: []agentruntime.Change{{Path: "total.go", Deleted: true}}}, failure
	})}
	input := CandidateInput{files: map[string][]byte{"total.go": []byte("a")}}
	first, err := d.Propose(t.Context(), input, "")
	if err != nil || !first.Stopped || len(first.Edits) != 1 || !first.Edits[0].Delete {
		t.Fatalf("unexpected proposal: %+v %v", first, err)
	}
	stopped, failure = false, sandbox.ErrStopUnconfirmed
	second, err := d.Propose(t.Context(), input, "Approved checks failed.")
	if !errors.Is(err, sandbox.ErrStopUnconfirmed) || second.Stopped || len(second.Edits) != 0 {
		t.Fatalf("unconfirmed stop exposed a proposal: %+v %v", second, err)
	}
	if attempts[0].ID == attempts[1].ID || !strings.Contains(attempts[1].Prompt, "Approved checks failed.") {
		t.Fatalf("repair reused its identity or lost feedback: %+v", attempts)
	}
}

// TestCodexAppServerCandidate runs the real workflow: base proof, native Codex
// edits in the sandbox, independent verification and review.
func TestCodexAppServerCandidate(t *testing.T) {
	image, verifier := os.Getenv("GAO_CODEX_RUNTIME_IMAGE"), os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" || verifier == "" {
		t.Skip("run scripts/test-codex-native.sh with GAO_CODEX_PROBE_CASE=managed")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	commands := func(edits []Edit) (result []string) {
		for _, edit := range edits {
			result = append(result, codex.WriteFile(edit.Path, string(edit.Contents)))
		}
		return result
	}
	wrong := []Edit{{Path: "total.go", Contents: []byte("package subject\n\nfunc Total(ids []string) int { return (len(ids) + 0) * 100 }\n")}}
	for _, tc := range []struct {
		name    string
		scripts [][]string
		want    error
		repairs int
	}{
		{"multiple files", [][]string{commands(fixedEdits())}, nil, 0},
		{"repair after a failed check", [][]string{commands(wrong), commands(fixedEdits())}, nil, 1},
		{"wrong fix is not accepted", [][]string{commands(wrong)}, ErrRepairLimit, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, p, w := fixture(t, brokenCandidateBase, verifier)
			p.Limits.MaxRepairs = tc.repairs
			frozen, err := Freeze(b, p, w, candidatePlan(), map[string][]byte{"regression_test.go": []byte(testFixture)})
			if err != nil {
				t.Fatal(err)
			}
			journal := t.TempDir()
			if err := os.Chmod(journal, 0700); err != nil {
				t.Fatal(err)
			}
			s := Service{Approvals: &approvals{plan: frozen.PlanDigest(), bundle: frozen.BundleDigest()},
				Preparer: goverify.Preparer{GoBinary: filepath.Join(runtime.GOROOT(), "bin", "go")},
				Verifier: goverify.Verifier{JournalDir: journal, DockerBinary: docker}}
			proof, err := s.ProveBase(t.Context(), frozen, p, w)
			if err != nil {
				t.Fatal(err)
			}
			manager, err := sandbox.New(filepath.Join(t.TempDir(), "developer"), docker, image, codex.OfflineLimits())
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			developer := &RuntimeDeveloper{AttemptID: fmt.Sprintf("candidate-%d", time.Now().UnixNano()), Prompt: "Fix the duplicate total.", Writable: candidatePlan().ChangePaths,
				Runner: attemptFunc(func(a agentruntime.Attempt) (agentruntime.Outcome, error) {
					script := offlinefixture.Script{Commands: tc.scripts[calls]}
					calls++
					return codex.OfflineRuntime(manager, image, agent.Developer, script).Run(t.Context(), a)
				})}
			reviewer := reviewFunc(func(_ context.Context, input CandidateInput) (Review, error) {
				return Review{CandidateDigest: input.Digest(), Approved: true}, nil
			})
			candidate, evidence, err := s.RunCandidate(t.Context(), frozen, p, w, proof, developer, reviewer)
			if !errors.Is(err, tc.want) || evidence.Verified != (tc.want == nil) || calls != len(tc.scripts) {
				t.Fatalf("want %v, got %v after %d attempts: %+v", tc.want, err, calls, evidence)
			}
			if tc.want == nil && (!candidate.VerifyDigest() || evidence.Repairs != tc.repairs || !slices.Equal(evidence.ChangedPaths, []string{"total.go", "unique.go"})) {
				t.Fatalf("unexpected candidate: %+v", evidence)
			}
		})
	}
}
