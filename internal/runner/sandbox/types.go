// Package sandbox supervises isolated, disposable Docker workloads. It does
// not grant workflow approval or accept a candidate on a runtime's assertion.
package sandbox

import (
	"errors"
	"time"
)

var ErrStopUnconfirmed = errors.New("sandbox termination unconfirmed")
var ErrAlreadySubmitted = errors.New("sandbox job already submitted; reconcile instead of retrying")
var ErrBusy = errors.New("sandbox lifecycle is owned by another process")
var ErrOutputLimit = errors.New("sandbox output limit exceeded")

type Limits struct {
	// ExecutableWorkspace is explicit opt-in for compiled-code verification.
	ExecutableWorkspace bool
	CPUs                int
	MemoryBytes         int64
	WorkspaceBytes      int64
	PIDs                int
	Timeout             time.Duration
}

func DefaultLimits() Limits {
	return Limits{CPUs: 1, MemoryBytes: 256 << 20, WorkspaceBytes: 32 << 20, PIDs: 32, Timeout: time.Minute}
}

type Job struct {
	ID    string
	Files map[string][]byte
	Argv  []string
	// ExportPaths optionally selects input files to snapshot, excluding build caches.
	// Empty retains the complete-workspace export used by existing callers.
	ExportPaths []string
	// OnOutput is a trusted, prompt-returning consumer, e.g. a JSON decoder.
	// It receives stdout only; callers must treat it as untrusted data.
	OnOutput func([]byte)
}

type Result struct {
	JobID       string `json:"job_id"`
	ContainerID string `json:"container_id,omitempty"`
	Stopped     bool   `json:"stopped"`
	Quarantined bool   `json:"quarantined"`
	Reason      string `json:"reason,omitempty"`
	// Files is an immutable, bounded snapshot, not a shared live workspace.
	// It is withheld unless the complete container is confirmed stopped.
	Files    map[string][]byte `json:"-"`
	ExitCode *int              `json:"exit_code,omitempty"`
	Stdout   []byte            `json:"-"`
}
