package workflow

import (
	"encoding/json"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"testing"
)

func TestAssignedBindingJSONBRoundTrip(t *testing.T) {
	w := LiveFixture{ConfigDigest: "configured", RoleBindings: map[agent.Role]json.RawMessage{agent.Planner: json.RawMessage(`{"runtime":"claude","version":"pinned","profile":{"id":"lead","priority":100}}`)}}
	b := LiveBundle{ConfigDigest: "configured", RoleBindings: map[agent.Role]json.RawMessage{agent.Planner: json.RawMessage(`{"profile":{"priority":100,"id":"lead"},"version":"pinned","runtime":"claude"}`)}}
	if !w.matchesConfiguration(b) {
		t.Fatal("JSONB field order invalidated identical binding")
	}
	b.RoleBindings[agent.Planner] = json.RawMessage(`{"runtime":"codex","version":"pinned","profile":{"id":"lead","priority":100}}`)
	if w.matchesConfiguration(b) {
		t.Fatal("changed runtime binding accepted")
	}
}
