// Package routing selects an explicitly permitted runtime before submission.
// Priority affects dispatch only; it never grants execution or approval rights.
package routing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
)

type Binding struct {
	Runtime string      `json:"runtime"`
	Model   agent.Model `json:"model"`
}
type Profile struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Mode        string    `json:"mode"`
	Priority    int       `json:"priority"`
	Roles       []string  `json:"roles"`
	Permissions []string  `json:"permissions"`
	Providers   []Binding `json:"providers"`
}
type Backend struct {
	Version   string
	Generator agent.Generator
	// Ready checks local availability and containment without a model request.
	Ready          func(context.Context) error
	RuntimeVersion string
	ConfigDigest   string
}
type Router struct {
	profiles map[string]Profile
	backends map[string]Backend
	digest   string
}
type Info struct {
	Runtime             string              `json:"runtime"`
	Version             string              `json:"version"`
	Profile             agent.Profile       `json:"profile"`
	Role                string              `json:"role"`
	ParentProfileID     string              `json:"parent_profile_id,omitempty"`
	EffectivePriority   int                 `json:"effective_priority"`
	PolicyDigest        string              `json:"policy_digest"`
	RuntimeConfigDigest string              `json:"runtime_config_digest,omitempty"`
	ExecutionKind       agent.ExecutionKind `json:"execution_kind"`
	SelectionDigest     string              `json:"selection_digest"`
}
type Selection struct {
	info      Info
	generator agent.Generator
}

func (s Selection) Info() Info { return s.info }
func (s Selection) Generate(ctx context.Context, p agent.Profile, prompt string) (agent.Generation, error) {
	if s.info.ExecutionKind != agent.ModelText || s.generator == nil || p != s.info.Profile {
		return agent.Generation{Stopped: true}, errors.New("profile differs from approved selection")
	}
	// Deliberately one call: no post-submission retry/fallback, even if stopped.
	return s.generator.Generate(ctx, p, prompt)
}
func New(profiles []Profile, backends map[string]Backend) (*Router, error) {
	raw, err := json.Marshal(profiles)
	if err != nil {
		return nil, err
	}
	var frozen []Profile
	if err = json.Unmarshal(raw, &frozen); err != nil {
		return nil, err
	}
	r := &Router{profiles: map[string]Profile{}, backends: map[string]Backend{}, digest: hash(raw)}
	for id, b := range backends {
		if !slices.Contains([]string{"opencode", "claude", "codex", "gemini"}, id) || b.Version == "" || b.Generator == nil || b.Ready == nil {
			return nil, errors.New("invalid runtime registration")
		}
		r.backends[id] = b
	}
	for _, p := range frozen {
		if !cli.Identifier(p.ID) || p.Name == "" || p.Priority < 0 || p.Priority > 1000 || (p.Mode != "primary" && p.Mode != "subagent") || len(p.Roles) == 0 || len(p.Providers) == 0 {
			return nil, errors.New("invalid profile policy")
		}
		if _, ok := r.profiles[p.ID]; ok {
			return nil, errors.New("duplicate profile")
		}
		for _, permission := range p.Permissions {
			if permission != "generate_text" && permission != "delegate" && permission != "develop_in_sandbox" {
				return nil, errors.New("AI profiles cannot approve, execute tools or publish")
			}
		}
		if !slices.Contains(p.Permissions, "generate_text") || p.Mode == "subagent" && slices.Contains(p.Permissions, "delegate") {
			return nil, errors.New("invalid delegation permissions")
		}
		for _, role := range p.Roles {
			if !slices.Contains([]string{"planner", "test_author", "developer", "reviewer", "publication_author"}, role) {
				return nil, errors.New("unsupported model role")
			}
		}
		for _, binding := range p.Providers {
			expected := map[string]string{"claude": "anthropic", "codex": "openai", "gemini": "google"}
			if _, ok := r.backends[binding.Runtime]; !ok {
				return nil, errors.New("unregistered runtime in policy")
			}
			if !cli.Identifier(binding.Model.ID) || !cli.Identifier(binding.Model.ProviderID) {
				return nil, errors.New("invalid model binding")
			}
			if id, ok := expected[binding.Runtime]; ok && (id != binding.Model.ProviderID || binding.Model.Variant != "") {
				return nil, errors.New("unsupported native model binding")
			}
		}
		r.profiles[p.ID] = p
	}
	if len(r.profiles) == 0 {
		return nil, errors.New("empty profile policy")
	}
	return r, nil
}
func (r *Router) Digest() string { return r.digest }

// Select is pre-submission only. Persist its exact digest in a new operation/
// approval snapshot before Generate. A different selection invalidates approval.
func (r *Router) Select(ctx context.Context, profileID, role, parentID string) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	return r.selectFrom(ctx, profileID, role, parentID, nil)
}

// SelectBinding narrows a task role to an exact administrator-allowed binding.
// It never broadens the profile policy or silently uses a different runtime.
func (r *Router) SelectBinding(ctx context.Context, profileID, role, parentID string, binding Binding) (Selection, error) {
	return r.selectFrom(ctx, profileID, role, parentID, &binding)
}

func (r *Router) selectFrom(ctx context.Context, profileID, role, parentID string, requested *Binding) (Selection, error) {
	if err := ctx.Err(); err != nil {
		return Selection{}, err
	}
	p, ok := r.profiles[profileID]
	if !ok || !slices.Contains(p.Roles, role) {
		return Selection{}, errors.New("role not permitted")
	}
	if requested != nil && !slices.Contains(p.Providers, *requested) {
		return Selection{}, errors.New("task binding exceeds profile policy")
	}
	priority := p.Priority
	if p.Mode == "subagent" {
		parent, ok := r.profiles[parentID]
		if !ok || parent.Mode != "primary" || !slices.Contains(parent.Permissions, "delegate") || !slices.Contains(parent.Roles, role) || parent.ID == p.ID {
			return Selection{}, errors.New("delegation not permitted")
		}
		priority = max(priority, parent.Priority)
	} else if parentID != "" {
		return Selection{}, errors.New("primary cannot claim delegated authority")
	}
	for _, binding := range p.Providers {
		if requested != nil && binding != *requested {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Selection{}, err
		}
		backend := r.backends[binding.Runtime]
		if err := backend.Ready(ctx); err != nil {
			if ctx.Err() != nil {
				return Selection{}, ctx.Err()
			}
			if errors.Is(err, cli.ErrUnavailable) {
				continue
			}
			return Selection{}, fmt.Errorf("runtime preflight blocked: %w", err)
		}
		info := Info{RuntimeConfigDigest: backend.ConfigDigest, ExecutionKind: agent.ModelText, Runtime: binding.Runtime, Version: backend.Version, Profile: agent.Profile{ID: p.ID, Mode: p.Mode, Priority: p.Priority, Model: binding.Model}, Role: role, ParentProfileID: parentID, EffectivePriority: priority, PolicyDigest: r.digest}
		raw, _ := json.Marshal(info)
		info.SelectionDigest = hash(raw)
		return Selection{info: info, generator: backend.Generator}, nil
	}
	return Selection{}, cli.ErrUnavailable
}
func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

// ResolveTextAssignment cannot execute tools, Docker tests or publication. A
// developer isolated_runtime assignment requires a different executor contract.
func (r *Router) ResolveTextAssignment(ctx context.Context, assignment agent.RoleAssignment) (Selection, error) {
	if assignment.Kind != agent.ModelText || assignment.Agent == nil || !slices.Contains([]agent.Role{agent.Planner, agent.TestAuthor, agent.Reviewer, agent.PublicationAuthor}, assignment.Role) {
		return Selection{}, errors.New("assignment requires its dedicated runtime or trusted executor")
	}
	a := assignment.Agent
	return r.SelectBinding(ctx, a.ProfileID, string(assignment.Role), a.ParentProfileID, Binding{Runtime: a.Runtime, Model: a.Model})
}
