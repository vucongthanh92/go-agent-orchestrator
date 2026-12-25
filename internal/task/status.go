package task

import "time"

type RunStatus struct {
	ID                string     `json:"run_id"`
	TaskID            string     `json:"task_id"`
	State             string     `json:"state"`
	StateVersion      int64      `json:"state_version"`
	BaseSHA           string     `json:"base_sha"`
	CandidateSHA      *string    `json:"candidate_sha"`
	PlanDigest        *string    `json:"plan_digest"`
	TestsDigest       *string    `json:"tests_digest"`
	PolicyDigest      string     `json:"policy_digest"`
	StopReason        *string    `json:"stop_reason"`
	CancelRequestedAt *time.Time `json:"cancel_requested_at"`
}

type Status struct {
	ID   string      `json:"task_id"`
	Runs []RunStatus `json:"runs"`
}
