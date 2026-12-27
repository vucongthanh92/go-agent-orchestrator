package workflow

import (
	"encoding/json"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"runtime"
)

// Proposal is data for human review, never executable input from a ticket.
type Proposal struct {
	RoleBindings     map[agent.Role]json.RawMessage `json:"role_bindings,omitempty"`
	PublicationDraft *PublicationDraft              `json:"publication_draft,omitempty"`
	TaskPlan         *agent.TaskPlan                `json:"task_plan,omitempty"`
	Runtime          string                         `json:"runtime,omitempty"`
	ConfigDigest     string                         `json:"config_digest,omitempty"`
	VerifierImage    string                         `json:"verifier_image,omitempty"`
	Profiles         []agent.Profile                `json:"profiles,omitempty"`
	TestSummary      string                         `json:"test_summary,omitempty"`
	FixtureID        string                         `json:"fixture_id"`
	Plan             string                         `json:"plan"`
	PlanDigest       string                         `json:"plan_digest"`
	AllowedPaths     []string                       `json:"allowed_paths"`
	Files            map[string]string              `json:"acceptance_files,omitempty"`
	Commands         [][]string                     `json:"commands,omitempty"`
	Toolchain        string                         `json:"toolchain,omitempty"`
	TestsDigest      string                         `json:"tests_digest,omitempty"`
}

func FixtureProposal(includeTests bool) Proposal {
	plan, tests := FixtureContract()
	result := Proposal{FixtureID: "duplicate-credit-v1", Plan: fixturePlan, PlanDigest: plan, AllowedPaths: []string{"credit.go"}}
	if includeTests {
		result.Files = map[string]string{"go.mod": fixtureModule, "credit_test.go": acceptance}
		result.Commands = fixtureCommands()
		result.Toolchain = runtime.Version()
		result.TestsDigest = tests
	}
	return result
}
