package agent

import (
	"context"
	"encoding/json"
	"errors"
)

type Model struct {
	ProviderID string `json:"providerID"`
	ID         string `json:"id"`
	Variant    string `json:"variant,omitempty"`
}

type Profile struct {
	ID       string `json:"id"`
	Mode     string `json:"mode"`
	Priority int    `json:"priority"`
	Model    Model  `json:"model"`
}

type Generation struct {
	Text          string
	Stopped       bool
	SessionID     string
	ReportedUsage json.RawMessage
	NativeRetries int
	// Token and monetary usage remain unknown unless independently reported.
}

type Generator interface {
	Generate(context.Context, Profile, string) (Generation, error)
}

// SessionGenerator can report a native session as soon as it exists. The
// observer must be bounded; an observer failure must stop the local runtime.
type SessionGenerator interface {
	GenerateObserved(context.Context, Profile, string, func(string) error) (Generation, error)
}

// RoleGenerator dispatches a frozen task role without disguising a Developer
// runtime as a text generator. The caller journals the role before submission.
type RoleGenerator interface {
	GenerateRole(context.Context, Role, Profile, string, func(string) error) (Generation, error)
}

var ErrStopUnconfirmed = errors.New("agent runtime termination unconfirmed; quarantine required")
