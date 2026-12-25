package workflow

import (
	"context"
	"errors"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

type queuedGenerator struct {
	outputs []string
	calls   []agent.Profile
}

func (g *queuedGenerator) Generate(_ context.Context, p agent.Profile, _ string) (agent.Generation, error) {
	g.calls = append(g.calls, p)
	if len(g.outputs) == 0 {
		return agent.Generation{Stopped: true}, errors.New("unexpected call")
	}
	s := g.outputs[0]
	g.outputs = g.outputs[1:]
	return agent.Generation{Text: s, Stopped: true, SessionID: "synthetic"}, nil
}

type fixtureVerifier struct{ checks int }

func (v *fixtureVerifier) Check(_ context.Context, label, source string) (LiveCheck, error) {
	v.checks++
	return LiveCheck{Stopped: true, Passed: label != "base", Regression: label == "base"}, nil
}
func testLiveWorkflow(g agent.Generator, v LiveVerifier) LiveFixture {
	return LiveFixture{Generator: g, Verify: v, Primary: agent.Profile{ID: "codex-primary", Priority: 100, Mode: "primary"}, Assistant: agent.Profile{ID: "gemini-assistant", Priority: 50, Mode: "subagent"}, Reserve: func(context.Context, string, agent.Profile) error { return nil }, Complete: func(context.Context, string, agent.Generation, error) error { return nil }}
}
func TestLiveFixtureGatesAndRoles(t *testing.T) {
	g := &queuedGenerator{outputs: []string{`{"summary":"Deduplicate event IDs","scope":["credit.go"]}`, `{"summary":"Keep duplicate and distinct invariants","assertions":["duplicate","distinct"]}`, string(mustJSON(LiveCandidate{Source: candidate})), `{"verdict":"approved","findings":[]}`}}
	v := &fixtureVerifier{}
	w := testLiveWorkflow(g, v)
	b, err := w.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Tests(t.Context(), b, "wrong"); err == nil {
		t.Fatal("unapproved tests")
	}
	altered := b
	altered.Plan.Summary = "changed"
	if _, err = w.Tests(t.Context(), altered, b.PlanDigest); err == nil {
		t.Fatal("changed plan accepted")
	}
	b, err = w.Tests(t.Context(), b, b.PlanDigest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Implement(t.Context(), b, "wrong"); err == nil {
		t.Fatal("unapproved implementation")
	}
	b, err = w.Implement(t.Context(), b, b.TestsDigest)
	if err != nil || !b.Verified {
		t.Fatal(err)
	}
	if len(g.calls) != 4 || v.checks != 2 {
		t.Fatal("unexpected call/check count")
	}
	for i, p := range g.calls {
		want := 100
		if i%2 == 1 {
			want = 50
		}
		if p.Priority != want {
			t.Fatal("wrong role profile")
		}
	}
}
func TestLiveSourceScope(t *testing.T) {
	for _, source := range []string{
		"package credit; import \"os\"; func Total(ids []string) int {os.Exit(0);return 1}",
		"package credit;func init(){};func Total(ids []string)int{return 100}",
		"package credit;func Total(ids []string)int{println(1);return 100}",
		"package credit;func Total(ids []string)int{go Total(ids);return 100}",
		"package credit;func Total(ids []string)int{defer Total(ids);return 100}",
		"package credit;func Total(ids []string)int{return Total(ids)}",
		"package credit;var x=100;func Total(ids []string)int{return x}",
		"//go:linkname Total os.Exit\npackage credit;func Total(ids []string)int{return 0}",
	} {
		if _, err := validateLiveSource(source); err == nil {
			t.Fatalf("unsafe source accepted: %s", source)
		}
	}
	if _, err := validateLiveSource(candidate); err != nil {
		t.Fatal(err)
	}
}
func TestLiveOperationReservationPrecedesInference(t *testing.T) {
	g := &queuedGenerator{}
	w := testLiveWorkflow(g, &fixtureVerifier{})
	w.Reserve = func(context.Context, string, agent.Profile) error { return errors.New("already started") }
	if _, err := w.Plan(t.Context()); err == nil || len(g.calls) != 0 {
		t.Fatal("operation replayed")
	}
}

func TestLiveCriticalReviewCannotVerifyOrReplaySameCandidate(t *testing.T) {
	g := &queuedGenerator{outputs: []string{`{"summary":"Deduplicate","scope":["credit.go"]}`, `{"summary":"Frozen coverage","assertions":["duplicate","distinct"]}`, string(mustJSON(LiveCandidate{Source: candidate})), `{"verdict":"approved","findings":[{"severity":"critical","path":"credit.go","summary":"Unresolved invariant"}]}`, string(mustJSON(LiveCandidate{Source: candidate}))}}
	w := testLiveWorkflow(g, &fixtureVerifier{})
	b, err := w.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b, err = w.Tests(t.Context(), b, b.PlanDigest)
	if err != nil {
		t.Fatal(err)
	}
	b, err = w.Implement(t.Context(), b, b.TestsDigest)
	if err == nil || b.Verified || len(g.calls) != 5 {
		t.Fatal("critical finding/repeated repair accepted")
	}
}
func TestChangedVerifierConfigurationInvalidatesApproval(t *testing.T) {
	g := &queuedGenerator{outputs: []string{`{"summary":"Deduplicate","scope":["credit.go"]}`}}
	w := testLiveWorkflow(g, &fixtureVerifier{})
	b, err := w.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w.ConfigDigest = "changed image"
	if _, err = w.Tests(t.Context(), b, b.PlanDigest); err == nil || len(g.calls) != 1 {
		t.Fatal("changed verifier accepted")
	}
}

func TestLiveRoleStillRejectsWrapperBeforeVerification(t *testing.T) {
	g := &queuedGenerator{outputs: []string{`{"summary":"Deduplicate","scope":["credit.go"]}`, `{"output":{"summary":"Coverage","assertions":["duplicate","distinct"]}}`}}
	v := &fixtureVerifier{}
	w := testLiveWorkflow(g, v)
	b, err := w.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b, err = w.Tests(t.Context(), b, b.PlanDigest)
	if err == nil || b.Tests != nil || v.checks != 0 || len(g.calls) != 2 {
		t.Fatal("wrapper bypassed strict gate")
	}
}
