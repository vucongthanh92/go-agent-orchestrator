package routing

import (
	"context"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"testing"
)

type fakeGenerator struct {
	calls   int
	err     error
	stopped bool
}

func (f *fakeGenerator) Generate(context.Context, agent.Profile, string) (agent.Generation, error) {
	f.calls++
	return agent.Generation{Text: "fixture", Stopped: f.stopped}, f.err
}
func policy() []Profile {
	return []Profile{
		{ID: "codex-primary", Name: "Codex Primary", Mode: "primary", Priority: 100, Roles: []string{"planner", "developer", "test_author", "reviewer"}, Permissions: []string{"generate_text", "delegate"}, Providers: []Binding{{Runtime: "opencode", Model: agent.Model{ProviderID: "openai", ID: "fixture-model"}}, {Runtime: "codex", Model: agent.Model{ProviderID: "openai", ID: "fixture-model"}}}},
		{ID: "gemini-assistant", Name: "Gemini Assistant", Mode: "subagent", Priority: 50, Roles: []string{"test_author", "reviewer"}, Permissions: []string{"generate_text"}, Providers: []Binding{{Runtime: "gemini", Model: agent.Model{ProviderID: "google", ID: "fixture-model"}}}},
	}
}
func TestRoutingHierarchyAndNoReplay(t *testing.T) {
	primary, sub := &fakeGenerator{err: errors.New("ambiguous submission"), stopped: false}, &fakeGenerator{stopped: true}
	ready := func(context.Context) error { return nil }
	config := policy()
	r, err := New(config, map[string]Backend{"opencode": {Version: "fixture", Generator: primary, Ready: func(context.Context) error { return cli.ErrUnavailable }}, "codex": {Version: "fixture", Generator: primary, Ready: ready}, "gemini": {Version: "fixture", Generator: sub, Ready: ready}})
	if err != nil {
		t.Fatal(err)
	}
	config[0].Roles[0] = "publish" // constructor freezes the trusted policy.
	selected, err := r.Select(context.Background(), "codex-primary", "planner", "")
	if err != nil || selected.Info().Runtime != "codex" {
		t.Fatal("preflight fallback failed", err)
	}
	info := selected.Info()
	if info.SelectionDigest == "" || info.PolicyDigest != r.Digest() {
		t.Fatal("missing immutable evidence")
	}
	result, err := selected.Generate(context.Background(), info.Profile, "fixture")
	if err == nil || result.Stopped || primary.calls != 1 || sub.calls != 0 {
		t.Fatal("replayed ambiguous operation")
	}
	forged := info.Profile
	forged.Priority = 1000
	if _, err = selected.Generate(context.Background(), forged, "fixture"); err == nil || primary.calls != 1 {
		t.Fatal("profile mutation accepted")
	}
	for _, request := range [][3]string{{"gemini-assistant", "test_author", ""}, {"gemini-assistant", "developer", "codex-primary"}, {"codex-primary", "publish", ""}, {"codex-primary", "planner", "gemini-assistant"}} {
		if _, err = r.Select(context.Background(), request[0], request[1], request[2]); err == nil {
			t.Fatal("unauthorized hierarchy accepted", request)
		}
	}
	delegated, err := r.Select(context.Background(), "gemini-assistant", "test_author", "codex-primary")
	if err != nil || delegated.Info().EffectivePriority != 100 || delegated.Info().Profile.Priority != 50 {
		t.Fatal("bad delegation priority", err)
	}
}
func TestPolicyDeniesAuthorityAndPreflightErrors(t *testing.T) {
	for _, permission := range []string{"approve", "publish", "execute", "read_secrets"} {
		p := policy()[:1]
		p[0].Permissions = append(p[0].Permissions, permission)
		p[0].Providers = p[0].Providers[:1]
		if _, err := New(p, map[string]Backend{"opencode": {Version: "fixture", Generator: &fakeGenerator{}, Ready: func(context.Context) error { return nil }}}); err == nil {
			t.Fatal("accepted privileged permission")
		}
	}
	g := &fakeGenerator{}
	p := policy()[:1]
	p[0].Providers = p[0].Providers[:1]
	r, err := New(p, map[string]Backend{"opencode": {Version: "fixture", Generator: g, Ready: func(context.Context) error { return errors.New("containment failed") }}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Select(context.Background(), "codex-primary", "planner", ""); err == nil || g.calls != 0 {
		t.Fatal("ignored preflight safety error")
	}
}
func TestSelectionChangesWithBackendVersion(t *testing.T) {
	p := policy()[:1]
	p[0].Providers = p[0].Providers[:1]
	get := func(version string) string {
		r, err := New(p, map[string]Backend{"opencode": {Version: version, Generator: &fakeGenerator{}, Ready: func(context.Context) error { return nil }}})
		if err != nil {
			t.Fatal(err)
		}
		s, err := r.Select(context.Background(), "codex-primary", "planner", "")
		if err != nil {
			t.Fatal(err)
		}
		return s.Info().SelectionDigest
	}
	if get("v1") == get("v2") {
		t.Fatal("runtime version did not invalidate selection")
	}
}

func TestNoFallbackEvenAfterStoppedError(t *testing.T) {
	first, second := &fakeGenerator{stopped: true, err: errors.New("provider failure")}, &fakeGenerator{stopped: true}
	p := policy()[:1]
	r, err := New(p, map[string]Backend{
		"opencode": {Version: "fixture", Generator: first, Ready: func(context.Context) error { return nil }},
		"codex":    {Version: "fixture", Generator: second, Ready: func(context.Context) error { return nil }},
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Select(context.Background(), "codex-primary", "planner", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Generate(context.Background(), s.Info().Profile, "fixture"); err == nil || first.calls != 1 || second.calls != 0 {
		t.Fatal("unsafe automatic provider replay")
	}
}

func TestTaskBindingsCannotBroadenPermissionsOrExecuteTrustedRoles(t *testing.T) {
	p := policy()[:1]
	p[0].Roles = append(p[0].Roles, "publication_author")
	first, second := &fakeGenerator{stopped: true}, &fakeGenerator{stopped: true}
	r, err := New(p, map[string]Backend{
		"opencode": {Version: "fixture", Generator: first, Ready: func(context.Context) error { return nil }},
		"codex":    {Version: "fixture", Generator: second, Ready: func(context.Context) error { return nil }},
	})
	if err != nil {
		t.Fatal(err)
	}
	a := agent.RoleAssignment{Role: agent.PublicationAuthor, Kind: agent.ModelText, Agent: &agent.AssignedAgent{ProfileID: "codex-primary", Runtime: "codex", Model: agent.Model{ProviderID: "openai", ID: "fixture-model"}}}
	s, err := r.ResolveTextAssignment(context.Background(), a)
	if err != nil || s.Info().Runtime != "codex" {
		t.Fatal("task binding ignored", err)
	}
	if _, err = s.Generate(context.Background(), s.Info().Profile, "fixture PR text"); err != nil || first.calls != 0 || second.calls != 1 {
		t.Fatal("wrong runtime invoked")
	}
	a.Agent.Model.ID = "unapproved-model"
	if _, err = r.ResolveTextAssignment(context.Background(), a); err == nil {
		t.Fatal("widened model allowlist")
	}
	for _, role := range []agent.Role{agent.Developer, agent.TestExecutor, agent.Publisher} {
		a.Role = role
		if _, err = r.ResolveTextAssignment(context.Background(), a); err == nil {
			t.Fatal("model acquired trusted runtime role", role)
		}
	}
}

func TestExactTaskBindingDoesNotSilentlyFallBack(t *testing.T) {
	p := policy()[:1]
	r, err := New(p, map[string]Backend{
		"opencode": {Version: "fixture", Generator: &fakeGenerator{}, Ready: func(context.Context) error { return nil }},
		"codex":    {Version: "fixture", Generator: &fakeGenerator{}, Ready: func(context.Context) error { return cli.ErrUnavailable }},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SelectBinding(context.Background(), "codex-primary", "planner", "", p[0].Providers[1]); !errors.Is(err, cli.ErrUnavailable) {
		t.Fatal("changed pinned task provider silently")
	}
}

func TestRuntimeConfigurationChangesSelectionEvidence(t *testing.T) {
	p := policy()[:1]
	p[0].Providers = p[0].Providers[:1]
	selectDigest := func(config string) string {
		r, err := New(p, map[string]Backend{"opencode": {Version: "same-version", ConfigDigest: config, Generator: &fakeGenerator{}, Ready: func(context.Context) error { return nil }}})
		if err != nil {
			t.Fatal(err)
		}
		s, err := r.Select(context.Background(), "codex-primary", "planner", "")
		if err != nil {
			t.Fatal(err)
		}
		return s.Info().SelectionDigest
	}
	if selectDigest("first-configuration") == selectDigest("changed-configuration") {
		t.Fatal("changed runtime configuration reused approval binding")
	}
}
