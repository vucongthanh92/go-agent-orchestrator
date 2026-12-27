package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Role is a workflow responsibility, independent of primary/subagent and provider.
type Role string

const (
	Planner           Role = "planner"
	TestAuthor        Role = "test_author"
	Developer         Role = "developer"
	TestExecutor      Role = "test_executor"
	Reviewer          Role = "reviewer"
	PublicationAuthor Role = "publication_author"
	Publisher         Role = "publisher"
)

type ExecutionKind string

const (
	ModelText       ExecutionKind = "model_text"
	IsolatedRuntime ExecutionKind = "isolated_runtime"
	DockerTests     ExecutionKind = "docker_tests"
	GoGitHub        ExecutionKind = "go_github"
)

// AssignedAgent selects one explicitly permitted profile/runtime/model. This
// client-independent metadata is not authentication or an execution grant.
type AssignedAgent struct {
	ProfileID       string `json:"profile_id"`
	ParentProfileID string `json:"parent_profile_id,omitempty"`
	Runtime         string `json:"runtime"`
	Model           Model  `json:"model"`
}
type RoleAssignment struct {
	Role  Role           `json:"role"`
	Kind  ExecutionKind  `json:"kind"`
	Agent *AssignedAgent `json:"agent,omitempty"`
}
type TaskPlan struct {
	TaskID      string           `json:"task_id"`
	ProjectID   string           `json:"project_id"`
	Revision    int              `json:"revision"`
	Assignments []RoleAssignment `json:"assignments"`
}

// PlanSnapshot owns a frozen copy; mutation requires a new revision/digest and
// renewed approval at the durable workflow boundary, not an in-place update.
type PlanSnapshot struct {
	raw    []byte
	digest string
}

func (s PlanSnapshot) Digest() string { return s.digest }
func (s PlanSnapshot) Plan() TaskPlan { var p TaskPlan; _ = json.Unmarshal(s.raw, &p); return p }
func FreezeTaskPlan(p TaskPlan) (PlanSnapshot, error) {
	if strings.TrimSpace(p.TaskID) == "" || strings.TrimSpace(p.ProjectID) == "" || p.Revision < 1 {
		return PlanSnapshot{}, errors.New("task, project and assignment revision required")
	}
	expected := []Role{Planner, TestAuthor, Developer, TestExecutor, Reviewer, Publisher}
	if len(p.Assignments) == 7 {
		expected = []Role{Planner, TestAuthor, Developer, TestExecutor, Reviewer, PublicationAuthor, Publisher}
	}
	if len(p.Assignments) != len(expected) {
		return PlanSnapshot{}, errors.New("all six core workflow roles are required")
	}
	for i, a := range p.Assignments {
		if a.Role != expected[i] {
			return PlanSnapshot{}, errors.New("invalid, duplicated or out-of-order task role")
		}
		switch a.Role {
		case TestExecutor:
			if a.Kind != DockerTests || a.Agent != nil {
				return PlanSnapshot{}, errors.New("test executor must be deterministic Docker, not an LLM")
			}
		case Publisher:
			if a.Kind != GoGitHub || a.Agent != nil {
				return PlanSnapshot{}, errors.New("publisher must be trusted Go; assign PR text to publication_author")
			}
		default:
			want := ModelText
			if a.Role == Developer {
				want = IsolatedRuntime
			}
			if a.Kind != want || a.Agent == nil || strings.TrimSpace(a.Agent.ProfileID) == "" || strings.TrimSpace(a.Agent.Runtime) == "" || strings.TrimSpace(a.Agent.Model.ProviderID) == "" || strings.TrimSpace(a.Agent.Model.ID) == "" {
				return PlanSnapshot{}, errors.New("invalid model or runtime role assignment")
			}
			if a.Kind == IsolatedRuntime && !slices.Contains([]string{"opencode", "codex", "claude"}, a.Agent.Runtime) {
				return PlanSnapshot{}, errors.New("unsupported developer runtime")
			}
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return PlanSnapshot{}, err
	}
	sum := sha256.Sum256(raw)
	return PlanSnapshot{raw: raw, digest: hex.EncodeToString(sum[:])}, nil
}

// RequiredProfiles includes logical delegation parents, even when they do not
// execute a stage, so project/system scope cannot be bypassed through hierarchy.
func (p TaskPlan) RequiredProfiles() []string {
	var ids []string
	for _, a := range p.Assignments {
		if a.Agent == nil {
			continue
		}
		for _, id := range []string{a.Agent.ProfileID, a.Agent.ParentProfileID} {
			if id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}
