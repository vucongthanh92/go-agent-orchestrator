//go:build darwin || linux

package acceptance

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

const brokenCandidateBase = "package subject\nfunc Total(ids []string) int { return len(ids)*100 }\n"

func candidatePlan() Plan {
	plan := planFixture()
	plan.ChangePaths = []string{"total.go", "unique.go"}
	return plan
}

func fixedEdits() []Edit {
	return []Edit{
		{Path: "total.go", Contents: []byte("package subject\nfunc Total(ids []string) int { return unique(ids)*100 }\n")},
		{Path: "unique.go", Contents: []byte("package subject\nfunc unique(ids []string) int { seen:=map[string]bool{}; for _,id:=range ids { seen[id]=true }; return len(seen) }\n")},
	}
}

func TestCandidateScope(t *testing.T) {
	b, p, w := fixture(t, brokenCandidateBase, "")
	f, err := Freeze(b, p, w, candidatePlan(), map[string][]byte{"regression_test.go": []byte(testFixture)})
	if err != nil {
		t.Fatal(err)
	}
	files := fixedEdits()
	derived, changed, err := buildCandidate(w, w.Files, p, f, files)
	if err != nil || !slices.Equal(changed, []string{"total.go", "unique.go"}) || derived.Digest == w.Digest || !w.VerifyDigest() {
		t.Fatal("candidate was not bound to the original checkout", changed, err)
	}
	files[0].Contents[0] = 'X'
	if !derived.VerifyDigest() {
		t.Fatal("candidate shares Developer-owned bytes")
	}
	for _, name := range []string{"regression_test.go", ".github/workflows/ci.yml", "other.go", "go.mod", "../total.go", "unique.go/child"} {
		if _, _, err := buildCandidate(w, w.Files, p, f, []Edit{{Path: name, Contents: []byte("change")}}); !errors.Is(err, ErrCandidateScope) {
			t.Errorf("unexpected scope approval for %q: %v", name, err)
		}
	}
}

type developFunc func(context.Context, CandidateInput, string) (Development, error)

func (f developFunc) Propose(ctx context.Context, input CandidateInput, feedback string) (Development, error) {
	return f(ctx, input, feedback)
}

type reviewFunc func(context.Context, CandidateInput) (Review, error)

func (f reviewFunc) Review(ctx context.Context, input CandidateInput) (Review, error) {
	return f(ctx, input)
}

func TestDockerCandidateWorkflow(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires a locally pinned Go verifier image")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                    string
		limit, repairs, reviews int
		first, stale, unknown   bool
		want                    error
	}{
		{name: "multifile_success", limit: 0, reviews: 1},
		{name: "repair_then_verify", limit: 1, repairs: 1, reviews: 1, first: true},
		{name: "zero_repair", limit: 0, first: true, want: ErrRepairLimit},
		{name: "read_only_review_can_request_repair", limit: 1, repairs: 1, reviews: 2},
		{name: "stale_review", limit: 1, reviews: 1, stale: true, want: ErrReview},
		{name: "unconfirmed_developer_stop", limit: 1, unknown: true, want: sandbox.ErrStopUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, p, w := fixture(t, brokenCandidateBase, image)
			p.Limits.MaxRepairs = tc.limit
			f, err := Freeze(b, p, w, candidatePlan(), map[string][]byte{"regression_test.go": []byte(testFixture)})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			s := Service{Approvals: &approvals{plan: f.PlanDigest(), bundle: f.BundleDigest()},
				Preparer: goverify.Preparer{GoBinary: filepath.Join(runtime.GOROOT(), "bin", "go")},
				Verifier: goverify.Verifier{JournalDir: dir, DockerBinary: docker}}
			proof, err := s.ProveBase(t.Context(), f, p, w)
			if err != nil {
				t.Fatal(err)
			}
			devCalls, reviewCalls := 0, 0
			developer := developFunc(func(_ context.Context, _ CandidateInput, feedback string) (Development, error) {
				devCalls++
				if devCalls == 2 && feedback == "" {
					t.Fatal("repair did not receive failure feedback")
				}
				if tc.unknown {
					return Development{}, nil
				}
				edits := fixedEdits()
				if tc.reviews == 2 && devCalls == 2 {
					edits[1].Contents = []byte("package subject\nfunc unique(ids []string) int { seen:=make(map[string]bool,len(ids)); for _,id:=range ids { seen[id]=true }; return len(seen) }\n")
				}
				if tc.first && devCalls == 1 {
					edits[1].Contents = []byte("package subject\nfunc unique(ids []string) int { return len(ids) }\n")
				}
				return Development{Edits: edits, Stopped: true}, nil
			})
			reviewer := reviewFunc(func(_ context.Context, input CandidateInput) (Review, error) {
				reviewCalls++
				if !slices.Equal(input.Paths(), []string{"go.mod", "total.go", "unique.go"}) || !slices.Equal(input.ChangedPaths(), []string{"total.go", "unique.go"}) {
					t.Fatal("review did not see expected read-only candidate")
				}
				data, _ := input.File("total.go")
				data[0] = 'X'
				again, _ := input.File("total.go")
				if again[0] == 'X' {
					t.Fatal("reviewer mutated candidate bytes")
				}
				digest := input.Digest()
				if tc.stale {
					digest = w.Digest
				}
				if tc.reviews == 2 && reviewCalls == 1 {
					return Review{CandidateDigest: digest, Feedback: "Please improve the implementation."}, nil
				}
				return Review{CandidateDigest: digest, Approved: true}, nil
			})
			candidate, result, err := s.RunCandidate(t.Context(), f, p, w, proof, developer, reviewer)
			if !errors.Is(err, tc.want) || result.Verified != (tc.want == nil) || result.Repairs != tc.repairs || reviewCalls != tc.reviews || devCalls != tc.repairs+1 {
				t.Fatalf("expected %v, got %v evidence %+v (developer %d reviewer %d)", tc.want, err, result, devCalls, reviewCalls)
			}
			if result.Verified && (!candidate.VerifyDigest() || !result.Regression[0].PassedRegression || result.Review.CandidateDigest != result.CandidateDigest) {
				t.Fatal("candidate, frozen test and review were not bound")
			}
			proof.Proven = false
			if _, _, err := s.RunCandidate(t.Context(), f, p, w, proof, developer, reviewer); !errors.Is(err, ErrProposal) {
				t.Fatal("mutated base proof accepted", err)
			}
			if candidate.Digest != "" && tc.want != nil {
				t.Fatal("unverified candidate exposed")
			}
			if !w.VerifyDigest() {
				t.Fatal(checkout.ErrRejected)
			}
		})
	}
}
