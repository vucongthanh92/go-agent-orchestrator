// Package agentruntime defines what every coding agent runtime must report and
// what the host accepts from it. Workload output is untrusted: it never proves
// a stop, a verified candidate or a permission.
package agentruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

type Capability string

const (
	// TextToolDenial: the model sees no tools and an injected call is refused.
	TextToolDenial Capability = "text_tool_denial"
	// ScopedEdit: the runtime can edit files in its staging workspace.
	ScopedEdit Capability = "scoped_edit"
	// ExternalIsolation: the runtime works without its own inner sandbox.
	ExternalIsolation Capability = "external_isolation"
	// ToolEvents: tool calls are reported, not inferred.
	ToolEvents Capability = "tool_events"
	// UsageReport: the runtime reports token usage. Missing usage is unknown.
	UsageReport Capability = "usage_report"
)

// Profile pins one runtime configuration. Observed lists only capabilities
// proven by a conformance run. Declared but untested ones must be left out.
type Profile struct {
	ID             string       `json:"id"`
	Runtime        string       `json:"runtime"`
	RuntimeVersion string       `json:"runtime_version"`
	Transport      string       `json:"transport"`
	AdapterVersion string       `json:"adapter_version"`
	ImageDigest    string       `json:"image_digest"`
	Backend        string       `json:"backend"`
	PolicyDigest   string       `json:"policy_digest"`
	Role           agent.Role   `json:"role"`
	Model          agent.Model  `json:"model"`
	Observed       []Capability `json:"observed"`
}

var digestPattern = regexp.MustCompile(`^(.+@)?sha256:[0-9a-f]{64}$`)

// required lists the capabilities a role cannot run without.
func required(role agent.Role) []Capability {
	switch role {
	case agent.Developer:
		return []Capability{ScopedEdit, ExternalIsolation, ToolEvents}
	case agent.Planner, agent.TestAuthor, agent.Reviewer, agent.PublicationAuthor:
		return []Capability{TextToolDenial, ToolEvents}
	default:
		return nil
	}
}

// Check fails closed before launch on an incomplete or unproven profile.
func (p Profile) Check() error {
	needs := required(p.Role)
	if needs == nil {
		return Fail(UnsupportedRuntime, "role has no model runtime")
	}
	for _, value := range []string{p.ID, p.Runtime, p.RuntimeVersion, p.Transport, p.AdapterVersion, p.Backend, p.PolicyDigest, p.Model.ProviderID, p.Model.ID} {
		if value == "" {
			return Fail(UnsupportedRuntime, "incomplete runtime profile")
		}
	}
	if !digestPattern.MatchString(p.ImageDigest) {
		return Fail(UnsupportedRuntime, "runtime image is not pinned by digest")
	}
	for _, capability := range needs {
		if !slices.Contains(p.Observed, capability) {
			return Fail(CapabilityMismatch, string(capability)+" has not been observed")
		}
	}
	return nil
}

// Fingerprint identifies the tested configuration. Any change, including a new
// capability claim, invalidates earlier conformance results.
func (p Profile) Fingerprint() string {
	p.Observed = slices.Clone(p.Observed)
	slices.Sort(p.Observed)
	return Digest(p)
}

// Digest hashes the JSON form of a trusted configuration value.
func Digest(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		panic("agentruntime: unencodable configuration: " + err.Error())
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
