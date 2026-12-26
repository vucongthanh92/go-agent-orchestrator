package task

import "errors"

var (
	ErrKeyConflict        = errors.New("idempotency key already used for another payload")
	ErrProjectUnavailable = errors.New("project or policy unavailable")
)

type Intake struct {
	Runtime     string   `json:"runtime,omitempty"`
	FixtureID   string   `json:"fixture_id,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	BaseSHA     string   `json:"base_sha"`
	Acceptance  []string `json:"acceptance,omitempty"`
}

type Receipt struct {
	TaskID string `json:"task_id"`
	RunID  string `json:"run_id"`
	State  string `json:"state"`
}
