package task

import "time"

type RunStatus struct {
	RecoveryStopConfirmedAt *time.Time `json:"recovery_stop_confirmed_at,omitempty"`
	ID                      string     `json:"run_id"`
	TaskID                  string     `json:"task_id"`
	State                   string     `json:"state"`
	StateVersion            int64      `json:"state_version"`
	BaseSHA                 string     `json:"base_sha"`
	CandidateSHA            *string    `json:"candidate_sha"`
	PlanDigest              *string    `json:"plan_digest"`
	TestsDigest             *string    `json:"tests_digest"`
	PolicyDigest            string     `json:"policy_digest"`
	StopReason              *string    `json:"stop_reason"`
	Execution               string     `json:"execution,omitempty"` // fixture, repository or handoff
	CancelRequestedAt       *time.Time `json:"cancel_requested_at"`
}

type Status struct {
	ID   string      `json:"task_id"`
	Runs []RunStatus `json:"runs"`
}
