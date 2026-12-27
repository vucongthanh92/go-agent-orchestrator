package routing

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

// Developer is a sandboxed file-producing runtime, not a text-only generator.
type Developer interface {
	Preflight(context.Context) error
	Develop(context.Context, agent.AssignedAgent, string) (agent.Generation, error)
}
type TaskDispatcher struct {
	plan       agent.TaskPlan
	selections map[agent.Role]Selection
	developers map[string]Developer
	digest     string
}

func (r *Router) PrepareTask(ctx context.Context, snapshot agent.PlanSnapshot, developers map[string]Developer) (*TaskDispatcher, error) {
	plan := snapshot.Plan()
	if _, err := agent.FreezeTaskPlan(plan); err != nil {
		return nil, err
	}
	d := &TaskDispatcher{plan: plan, selections: map[agent.Role]Selection{}, developers: map[string]Developer{}}
	evidence := []any{snapshot.Digest()}
	for _, a := range plan.Assignments {
		if a.Agent == nil {
			continue
		}
		var s Selection
		var err error
		if a.Kind == agent.IsolatedRuntime {
			profile, ok := r.profiles[a.Agent.ProfileID]
			if !ok || !slices.Contains(profile.Permissions, "develop_in_sandbox") {
				return nil, errors.New("profile cannot develop in sandbox")
			}
			developer := developers[a.Agent.Runtime]
			if developer == nil {
				return nil, errors.New("isolated developer runtime unavailable")
			}
			b := r.backends[a.Agent.Runtime]
			if b.RuntimeVersion == "" {
				return nil, errors.New("developer image/version pin required")
			}
			alternate := *r
			alternate.backends = map[string]Backend{}
			for id, value := range r.backends {
				alternate.backends[id] = value
			}
			b.Ready = developer.Preflight
			b.Version = b.RuntimeVersion
			alternate.backends[a.Agent.Runtime] = b
			s, err = alternate.SelectBinding(ctx, a.Agent.ProfileID, string(a.Role), a.Agent.ParentProfileID, Binding{Runtime: a.Agent.Runtime, Model: a.Agent.Model})
			if err == nil {
				s.info.ExecutionKind = agent.IsolatedRuntime
				s.info.SelectionDigest = ""
				raw, _ := json.Marshal(s.info)
				s.info.SelectionDigest = hash(raw)
			}
			d.developers[a.Agent.Runtime] = developer
		} else {
			s, err = r.ResolveTextAssignment(ctx, a)
		}
		if err != nil {
			return nil, err
		}
		d.selections[a.Role] = s
		evidence = append(evidence, s.Info())
	}
	raw, _ := json.Marshal(evidence)
	d.digest = hash(raw)
	return d, nil
}
func (d *TaskDispatcher) Digest() string { return d.digest }
func (d *TaskDispatcher) Profiles() map[agent.Role]agent.Profile {
	m := map[agent.Role]agent.Profile{}
	for role, s := range d.selections {
		m[role] = s.Info().Profile
	}
	return m
}
func (d *TaskDispatcher) GenerateRole(ctx context.Context, role agent.Role, p agent.Profile, prompt string, observer func(string) error) (agent.Generation, error) {
	s, ok := d.selections[role]
	if !ok || s.Info().Profile != p {
		return agent.Generation{Stopped: true}, errors.New("role selection mismatch")
	}
	var result agent.Generation
	var err error
	if s.info.ExecutionKind == agent.IsolatedRuntime {
		var assigned agent.AssignedAgent
		for _, a := range d.plan.Assignments {
			if a.Role == role {
				assigned = *a.Agent
			}
		}
		result, err = d.developers[s.info.Runtime].Develop(ctx, assigned, prompt)
	} else {
		result, err = s.Generate(ctx, p, prompt)
	}
	if err == nil && observer != nil && result.SessionID != "" {
		if observedErr := observer(result.SessionID); observedErr != nil {
			result.Text = ""
			return result, observedErr
		}
	}
	return result, err
}

func (d *TaskDispatcher) Bindings() map[agent.Role]json.RawMessage {
	out := map[agent.Role]json.RawMessage{}
	for role, s := range d.selections {
		raw, _ := json.Marshal(s.Info())
		out[role] = raw
	}
	return out
}
