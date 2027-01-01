//go:build darwin || linux

package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/modelchannel"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

func TestDockerDirectAPIDeveloper(t *testing.T) {
	image := os.Getenv("GAO_VERIFIER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires a locally pinned Linux ARM64 verifier")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	arch, err := exec.CommandContext(t.Context(), docker, "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image).Output()
	if err != nil || strings.TrimSpace(string(arch)) != "linux/arm64" {
		t.Fatalf("need ARM64 verifier: %q %v", arch, err)
	}
	b, profile, base := fixture(t, brokenCandidateBase, image)
	frozen, err := Freeze(b, profile, base, candidatePlan(), map[string][]byte{"regression_test.go": []byte(testFixture)})
	if err != nil {
		t.Fatal(err)
	}
	root := func() string {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	approvals := &approvals{plan: frozen.PlanDigest(), bundle: frozen.BundleDigest()}
	service := Service{Approvals: approvals, Preparer: goverify.Preparer{GoBinary: filepath.Join(runtime.GOROOT(), "bin", "go")},
		Verifier: goverify.Verifier{JournalDir: root(), DockerBinary: docker}}
	proof, err := service.ProveBase(t.Context(), frozen, profile, base)
	if err != nil || !proof.Proven || len(proof.Regression) != 1 || !proof.Regression[0].ExpectedFailure {
		t.Fatalf("base regression proof: %+v %v", proof, err)
	}

	for _, scenario := range []struct {
		name  string
		want  error
		calls int64
	}{
		{"candidate", nil, 1}, {"frozen edit", ErrCandidateScope, 1}, {"outside plan", ErrCandidateScope, 1},
		{"tool call", modelchannel.ErrResponse, 1}, {"stale approval", checkout.ErrNotReady, 0},
		{"wrong binding", modelchannel.ErrBinding, 0}, {"timeout", sandbox.ErrStopUnconfirmed, 1},
		{"zero budget", modelchannel.ErrLimit, 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req struct {
					Model, Input string
					Store        *bool
					ToolChoice   string `json:"tool_choice"`
					Tools        []json.RawMessage
					Metadata     map[string]string
					Text         struct{ Format struct{ Strict bool } }
				}
				if r.URL.Path != "/v1/responses" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture-direct-api" ||
					json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "fixture-model" || req.Store == nil || *req.Store ||
					req.ToolChoice != "none" || req.Tools == nil || len(req.Tools) != 0 || !req.Text.Format.Strict ||
					req.Metadata["role"] != "developer" || req.Metadata["run_id"] != b.RunID || !strings.Contains(req.Input, b.BaseSHA) ||
					!strings.Contains(req.Input, frozen.PlanDigest()) || strings.Contains(req.Input, "regression_test.go") {
					t.Error("unexpected Responses request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if scenario.name == "timeout" {
					select {
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
						t.Error("request did not stop")
					}
					return
				}
				item := map[string]any{"type": "function_call"}
				if scenario.name != "tool call" {
					edits := fixedEdits()
					if scenario.name == "frozen edit" {
						edits[0].Path = "regression_test.go"
					}
					if scenario.name == "outside plan" {
						edits[0].Path = "other.go"
					}
					wire := make([]map[string]string, 0, len(edits))
					for _, e := range edits {
						wire = append(wire, map[string]string{"path": e.Path, "contents": string(e.Contents)})
					}
					payload, _ := json.Marshal(map[string]any{"edits": wire})
					item = map[string]any{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": string(payload)}}}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "output": []any{item}})
			}))
			defer server.Close()
			cfg := modelchannel.OfflineConfig{Root: root(), Origin: server.URL, FixtureToken: "fixture-direct-api",
				Binding: modelchannel.Binding{RunID: b.RunID, Role: agent.Developer, ProfileID: "developer", Model: agent.Model{ProviderID: "openai", ID: "fixture-model"}},
				Limits:  modelchannel.Limits{Calls: 1, RequestBytes: 32 << 10, ResponseBytes: 32 << 10, Duration: time.Minute}}
			if scenario.name == "zero budget" {
				cfg.Limits.Calls = 0
			}
			if scenario.name == "timeout" {
				cfg.Limits.Duration = 400 * time.Millisecond
			}
			if scenario.name == "wrong binding" {
				cfg.Binding.RunID = "other-run"
			}
			channel, err := modelchannel.OpenResponsesOffline(cfg)
			if scenario.name == "zero budget" {
				if !errors.Is(err, scenario.want) || calls.Load() != 0 {
					t.Fatal("unfunded submission", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario.name == "stale approval" {
				approvals.revokeAt = approvals.calls + 1
			}
			reviewed := false
			reviewer := reviewFunc(func(_ context.Context, in CandidateInput) (Review, error) {
				reviewed = true
				return Review{CandidateDigest: in.Digest(), Approved: true}, nil
			})
			candidate, evidence, err := service.RunOfflineAPICandidate(t.Context(), frozen, profile, base, proof, channel, reviewer)
			if !errors.Is(err, scenario.want) || calls.Load() != scenario.calls {
				t.Fatalf("got error %v and %d requests", err, calls.Load())
			}
			if scenario.want == nil {
				if !reviewed || !evidence.Verified || !candidate.VerifyDigest() ||
					!slices.Equal(evidence.ChangedPaths, []string{"total.go", "unique.go"}) ||
					!evidence.Regression[0].PassedRegression || evidence.Base.BundleDigest != frozen.BundleDigest() {
					t.Fatalf("invalid candidate evidence: %+v", evidence)
				}
			} else if reviewed || candidate.Digest != "" || evidence.Verified {
				t.Fatal("rejected request reached review or exposed a candidate")
			}
			if !base.VerifyDigest() || !bytes.Equal(frozen.files["regression_test.go"], []byte(testFixture)) {
				t.Fatal("base or frozen tests were changed")
			}
			if _, err := modelchannel.OpenResponsesOffline(cfg); !errors.Is(err, modelchannel.ErrReplay) {
				t.Fatal("restart reopened the run role", err)
			}
		})
	}
}
