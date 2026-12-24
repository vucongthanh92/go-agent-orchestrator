package task

import "time"

type RunStatus struct {
	ID                string     `json:"run_id"`
	TaskID            string     `json:"task_id"`
	State             string     `json:"state"`
	StateVersion      int64      `json:"state_version"`
	CancelRequestedAt *time.Time `json:"cancel_requested_at"`
}

type Status struct {
	ID   string      `json:"task_id"`
	Runs []RunStatus `json:"runs"`
}
