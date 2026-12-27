package agent

import "testing"

func fixturePlan() TaskPlan {
	model := func(role Role, profile, runtime, provider string) RoleAssignment {
		return RoleAssignment{Role: role, Kind: ModelText, Agent: &AssignedAgent{ProfileID: profile, Runtime: runtime, Model: Model{ProviderID: provider, ID: "fixture-model"}}}
	}
	developer := model(Developer, "codex-primary", "codex", "openai")
	developer.Kind = IsolatedRuntime
	testAuthor := model(TestAuthor, "gemini-assistant", "gemini", "google")
	testAuthor.Agent.ParentProfileID = "codex-primary"
	return TaskPlan{TaskID: "task-a", ProjectID: "project-a", Revision: 1, Assignments: []RoleAssignment{
		model(Planner, "claude-primary", "claude", "anthropic"), testAuthor, developer,
		{Role: TestExecutor, Kind: DockerTests}, model(Reviewer, "claude-primary", "claude", "anthropic"),
		model(PublicationAuthor, "codex-primary", "codex", "openai"), {Role: Publisher, Kind: GoGitHub},
	}}
}
func TestTaskAssignmentSnapshot(t *testing.T) {
	p := fixturePlan()
	snapshot, err := FreezeTaskPlan(p)
	if err != nil {
		t.Fatal(err)
	}
	p.Assignments[0].Agent.Runtime = "codex"
	if snapshot.Plan().Assignments[0].Agent.Runtime != "claude" {
		t.Fatal("caller mutated frozen assignment")
	}
	copy := snapshot.Plan()
	copy.Assignments[0].Agent.Runtime = "gemini"
	if snapshot.Plan().Assignments[0].Agent.Runtime != "claude" {
		t.Fatal("returned plan mutated snapshot")
	}
	other := fixturePlan()
	other.TaskID = "task-b"
	other.Revision = 2
	other.Assignments[0].Agent = &AssignedAgent{ProfileID: "codex-primary", Runtime: "codex", Model: Model{ProviderID: "openai", ID: "fixture-model"}}
	second, err := FreezeTaskPlan(other)
	if err != nil || second.Digest() == snapshot.Digest() {
		t.Fatal("task-specific assignment was not bound")
	}
	if snapshot.Plan().Assignments[5].Role != PublicationAuthor || snapshot.Plan().Assignments[6].Kind != GoGitHub {
		t.Fatal("publication author gained publisher role")
	}
}
func TestTaskAssignmentBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*TaskPlan)
	}{
		{"LLM-executor", func(p *TaskPlan) { p.Assignments[3] = p.Assignments[0]; p.Assignments[3].Role = TestExecutor }},
		{"LLM-publisher", func(p *TaskPlan) { p.Assignments[6] = p.Assignments[5]; p.Assignments[6].Role = Publisher }},
		{"text-developer", func(p *TaskPlan) { p.Assignments[2].Kind = ModelText }},
		{"missing-review", func(p *TaskPlan) { p.Assignments = append(p.Assignments[:4], p.Assignments[5:]...) }},
		{"wrong-order", func(p *TaskPlan) { p.Assignments[1], p.Assignments[2] = p.Assignments[2], p.Assignments[1] }},
		{"missing-revision", func(p *TaskPlan) { p.Revision = 0 }},
		{"missing-profile", func(p *TaskPlan) { p.Assignments[0].Agent = nil }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := fixturePlan()
			tt.change(&p)
			if _, err := FreezeTaskPlan(p); err == nil {
				t.Fatal("accepted unsafe assignment")
			}
		})
	}
	p := fixturePlan()
	p.Assignments = append(p.Assignments[:5], p.Assignments[6:]...)
	if _, err := FreezeTaskPlan(p); err != nil {
		t.Fatal("optional publication author required", err)
	}
}

func TestRequiredProfilesIncludesUnassignedDelegationParent(t *testing.T) {
	p := fixturePlan()
	p.Assignments[1].Agent.ParentProfileID = "another-primary"
	ids := p.RequiredProfiles()
	found := false
	for _, id := range ids {
		if id == "another-primary" {
			found = true
		}
	}
	if !found {
		t.Fatal("delegation parent escaped project policy scope")
	}
}
