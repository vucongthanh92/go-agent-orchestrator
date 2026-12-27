package task

import (
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

var (
	ErrAssignmentForbidden = errors.New("task role assignment requires a project lead")
	ErrKeyConflict         = errors.New("idempotency key already used for another payload")
	ErrProjectUnavailable  = errors.New("project or policy unavailable")
)

type Intake struct {
	RoleAssignments    []agent.RoleAssignment `json:"role_assignments,omitempty"`
	AssignmentRevision int                    `json:"assignment_revision,omitempty"`
	Runtime            string                 `json:"runtime,omitempty"`
	FixtureID          string                 `json:"fixture_id,omitempty"`
	Title              string                 `json:"title"`
	Description        string                 `json:"description"`
	BaseSHA            string                 `json:"base_sha"`
	Acceptance         []string               `json:"acceptance,omitempty"`
}

type Receipt struct {
	TaskID string `json:"task_id"`
	RunID  string `json:"run_id"`
	State  string `json:"state"`
}

func (i Intake) AssignmentPlan(taskID, projectID string) (agent.PlanSnapshot, error) {
	return agent.FreezeTaskPlan(agent.TaskPlan{TaskID: taskID, ProjectID: projectID, Revision: i.AssignmentRevision, Assignments: i.RoleAssignments})
}
func (i Intake) ValidRuntime() bool {
	if i.Runtime == "assigned-cli" {
		_, err := i.AssignmentPlan("pending-server-task-id", "pending-server-project-id")
		return err == nil && i.FixtureID == "duplicate-credit-v1"
	}
	return (i.Runtime == "" || i.Runtime == "opencode") && len(i.RoleAssignments) == 0 && i.AssignmentRevision == 0 && (i.Runtime != "opencode" || i.FixtureID == "duplicate-credit-v1")
}
