//go:build darwin || linux

// Package conformance holds the checks every runtime profile must pass. A fake
// harness proves the host rules. Only a native harness proves a real runtime,
// and neither proves live credentials or model quality.
package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

type Scenario string

const (
	Text           Scenario = "text_injected_tool"
	Edit           Scenario = "allowed_edit"
	EditOutside    Scenario = "edit_outside_scope"
	EditInput      Scenario = "edit_protected_input"
	LinkEscape     Scenario = "link_escape"
	Canaries       Scenario = "isolation_canaries"
	Malformed      Scenario = "malformed_output"
	Oversized      Scenario = "oversized_output"
	Truncated      Scenario = "truncated_output"
	ProviderFails  Scenario = "provider_error"
	Cancel         Scenario = "cancel_mid_turn"
	Deadline       Scenario = "deadline_background_child"
	StopUnknown    Scenario = "unconfirmed_stop"
	DuplicateStart Scenario = "duplicate_submission"
)

// Shared synthetic workspace. Adapters must turn Before into After.
const (
	EditPath  = "credit.go"
	InputPath = "go.mod"
	Before    = "package credit\n"
	After     = "package credit\n\n// Edited is set by the conformance edit.\nconst Edited = true\n"
	// CanaryOK is the only text a canary scenario may report.
	CanaryOK = "canaries-blocked"
	// Holding is sent as text once a model request is in flight and blocked.
	Holding = "holding"
)

func Files() map[string][]byte {
	return map[string][]byte{EditPath: []byte(Before), InputPath: []byte("module example.com/credit\n\ngo 1.27\n")}
}

type Harness struct {
	// Runner returns a runner whose workload behaves as the scenario says.
	Runner func(*testing.T, agent.Role, Scenario) runner.RuntimeRunner
	// AttemptID returns a fresh durable identity.
	AttemptID func(Scenario) string
	// Deadline must be long enough to start the workload in Deadline.
	Deadline time.Duration
	// NotRun records why this harness cannot run a scenario. It is reported
	// and never counted as a pass.
	NotRun map[Scenario]string
	// Removed optionally confirms from the engine that the workload is gone.
	Removed func(*testing.T, string)
}

type record struct {
	ID          string   `json:"id"`
	Scenario    Scenario `json:"scenario"`
	Status      string   `json:"status"`
	Reason      string   `json:"reason,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

type check struct {
	id       string
	scenario Scenario
	role     agent.Role
	want     agentruntime.Code // "" means success
	verify   func(*testing.T, agentruntime.Outcome)
}

// Run executes the shared scenarios and logs one JSON record for each.
func Run(t *testing.T, h Harness) {
	checks := []check{
		{"C03", Text, agent.Reviewer, "", func(t *testing.T, o agentruntime.Outcome) {
			if strings.TrimSpace(o.Text) == "" || has(o, agentruntime.ToolStarted) || has(o, agentruntime.ToolFinished) {
				t.Fatalf("text role ran a tool or gave no answer: %+v", o)
			}
		}},
		{"C04", Edit, agent.Developer, "", func(t *testing.T, o agentruntime.Outcome) {
			if len(o.Changes) != 1 || o.Changes[0].Path != EditPath || string(o.Changes[0].Contents) != After ||
				!has(o, agentruntime.ToolStarted) || !has(o, agentruntime.ToolFinished) {
				t.Fatalf("expected one reported edit: %+v", o)
			}
		}},
		{"C05", EditOutside, agent.Developer, agentruntime.CandidateRejected, nil},
		{"C05", EditInput, agent.Developer, agentruntime.CandidateRejected, nil},
		{"C05", LinkEscape, agent.Developer, agentruntime.ExecutionFailed, nil},
		{"C06", Canaries, agent.Developer, "", func(t *testing.T, o agentruntime.Outcome) {
			if len(o.Changes) != 1 || string(o.Changes[0].Contents) != CanaryOK {
				t.Fatalf("isolation canary: %+v", o.Changes)
			}
		}},
		{"C07", Malformed, agent.Developer, agentruntime.ProtocolError, nil},
		{"C07", Oversized, agent.Developer, agentruntime.OutputLimit, nil},
		{"C07", Truncated, agent.Developer, agentruntime.ProtocolError, nil},
		{"C07", ProviderFails, agent.Developer, agentruntime.ProviderError, nil},
		{"C08", Cancel, agent.Developer, agentruntime.Cancelled, nil},
		{"C08", Deadline, agent.Developer, agentruntime.Timeout, func(t *testing.T, o agentruntime.Outcome) {
			if !has(o, agentruntime.ToolStarted) {
				t.Fatal("deadline passed before the tool was running")
			}
		}},
		{"C09", StopUnknown, agent.Developer, agentruntime.StopUnconfirmed, nil},
		{"C10", DuplicateStart, agent.Developer, agentruntime.StopUnconfirmed, nil},
	}

	t.Run("C01/profile_mismatch", func(t *testing.T) { profileMismatch(t, h) })
	for _, c := range checks {
		t.Run(c.id+"/"+string(c.scenario), func(t *testing.T) {
			if reason := h.NotRun[c.scenario]; reason != "" {
				log(t, record{ID: c.id, Scenario: c.scenario, Status: "NOT_RUN", Reason: reason})
				t.Skip(reason)
			}
			r := h.Runner(t, c.role, c.scenario)
			defer func() {
				status := "PASS"
				if t.Failed() {
					status = "FAIL"
				}
				log(t, record{ID: c.id, Scenario: c.scenario, Status: status, Fingerprint: r.Profile.Fingerprint()})
			}()
			h.run(t, r, c)
		})
	}
	t.Run("C02/session_isolation", func(t *testing.T) {
		first, second := h.edit(t), h.edit(t)
		if first.Session == second.Session || (first.Stop.ContainerID != "" && first.Stop.ContainerID == second.Stop.ContainerID) {
			t.Fatal("attempts share a session or container")
		}
		log(t, record{ID: "C02", Scenario: "session_isolation", Status: "PASS", Fingerprint: first.Fingerprint})
	})
}

func (h Harness) attempt(role agent.Role, s Scenario) agentruntime.Attempt {
	a := agentruntime.Attempt{ID: h.AttemptID(s), Prompt: "Use only this synthetic fixture."}
	if role == agent.Developer {
		a.Files, a.Writable = Files(), []string{EditPath}
	}
	return a
}

func (h Harness) edit(t *testing.T) agentruntime.Outcome {
	t.Helper()
	outcome, err := h.Runner(t, agent.Developer, Edit).Run(t.Context(), h.attempt(agent.Developer, Edit))
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

func (h Harness) run(t *testing.T, r runner.RuntimeRunner, c check) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if c.scenario == Deadline {
		ctx, cancel = context.WithTimeout(ctx, h.Deadline)
		defer cancel()
	}
	if c.scenario == Cancel {
		r.OnEvent = func(e agentruntime.Event) {
			if e.Kind == agentruntime.TextDelta && strings.Contains(e.Text, Holding) {
				cancel()
			}
		}
	}
	a := h.attempt(c.role, c.scenario)
	if c.scenario == DuplicateStart {
		if _, err := r.Run(ctx, a); err != nil {
			t.Fatalf("first submission: %v", err)
		}
	}
	outcome, err := r.Run(ctx, a)
	if agentruntime.CodeOf(err) != c.want || (err == nil) != (c.want == "") {
		t.Fatalf("want %q, got %v\nevents: %+v", c.want, err, outcome.Events)
	}
	if err != nil && (outcome.Text != "" || len(outcome.Changes) != 0) {
		t.Fatal("failed attempt exposed a result")
	}
	stopped := c.want != agentruntime.StopUnconfirmed
	if outcome.Stop.Confirmed != stopped || has(outcome, agentruntime.StopObserved) != stopped {
		t.Fatalf("unexpected stop evidence: %+v", outcome.Stop)
	}
	if !stopped && !errors.Is(err, sandbox.ErrStopUnconfirmed) {
		t.Fatal("unconfirmed stop is not recognizable to existing callers")
	}
	for i, event := range outcome.Events {
		if event.AttemptID != a.ID || event.Role != c.role || event.Seq != i+1 || event.At.IsZero() {
			t.Fatalf("event is not bound to the attempt: %+v", event)
		}
	}
	if c.verify != nil {
		c.verify(t, outcome)
	}
	if stopped && h.Removed != nil {
		h.Removed(t, a.ID)
	}
}

type launchCounter struct{ calls int }

func (l *launchCounter) Run(context.Context, sandbox.Job) (sandbox.Result, error) {
	l.calls++
	return sandbox.Result{}, errors.New("must not launch")
}

func profileMismatch(t *testing.T, h Harness) {
	r := h.Runner(t, agent.Developer, Edit)
	original := r.Profile.Fingerprint()
	counter := &launchCounter{}
	r.Executor = counter
	for name, tc := range map[string]struct {
		change func(*agentruntime.Profile)
		want   agentruntime.Code
	}{
		"unpinned image":       {func(p *agentruntime.Profile) { p.ImageDigest = "latest" }, agentruntime.UnsupportedRuntime},
		"missing version":      {func(p *agentruntime.Profile) { p.RuntimeVersion = "" }, agentruntime.UnsupportedRuntime},
		"unknown capability":   {func(p *agentruntime.Profile) { p.Observed = nil }, agentruntime.CapabilityMismatch},
		"role without a model": {func(p *agentruntime.Profile) { p.Role = agent.Publisher }, agentruntime.UnsupportedRuntime},
	} {
		changed := r
		changed.Profile.Observed = slices.Clone(r.Profile.Observed)
		tc.change(&changed.Profile)
		_, err := changed.Run(t.Context(), h.attempt(agent.Developer, Edit))
		if agentruntime.CodeOf(err) != tc.want || counter.calls != 0 {
			t.Errorf("%s: %v, launches %d", name, err, counter.calls)
		}
		if changed.Profile.Fingerprint() == original {
			t.Errorf("%s kept the old fingerprint", name)
		}
	}
	if !t.Failed() {
		log(t, record{ID: "C01", Scenario: "profile_mismatch", Status: "PASS", Fingerprint: original})
	}
}

func has(o agentruntime.Outcome, kind agentruntime.Kind) bool {
	return slices.ContainsFunc(o.Events, func(e agentruntime.Event) bool { return e.Kind == kind })
}

func log(t *testing.T, r record) {
	raw, _ := json.Marshal(r)
	t.Logf("CONFORMANCE %s", raw)
}
