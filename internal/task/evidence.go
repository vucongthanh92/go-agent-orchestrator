package task

import (
	"encoding/json"
	"time"
)

type AuditEvent struct {
	ID           string    `json:"id"`
	EventType    string    `json:"event_type"`
	StateVersion int64     `json:"state_version"`
	CreatedAt    time.Time `json:"created_at"`
}
type AuditPage struct {
	Events []AuditEvent `json:"events"`
	Next   string       `json:"next_cursor,omitempty"`
}
type Evidence struct {
	Current bool            `json:"current"`
	Report  json.RawMessage `json:"report"`
}
type Artifact struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

type RuntimeOperation struct {
	OperationKey  string          `json:"operation_key"`
	Kind          string          `json:"kind"`
	Profile       json.RawMessage `json:"profile"`
	InputDigest   *string         `json:"input_digest"`
	ParentKey     *string         `json:"parent_key"`
	Status        string          `json:"status"`
	SessionID     *string         `json:"session_id"`
	ReportedUsage json.RawMessage `json:"reported_usage"`
	StartedAt     time.Time       `json:"started_at"`
	EndedAt       *time.Time      `json:"ended_at"`
}
