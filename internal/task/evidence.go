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
