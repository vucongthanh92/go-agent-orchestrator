package agentruntime

import (
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

func TestCollectorRejectsUntrustedClaims(t *testing.T) {
	const start = `{"kind":"started","session":"s"}` + "\n"
	const end = `{"kind":"turn_finished","session":"s"}` + "\n"
	for _, tc := range []struct {
		name, stream string
		role         agent.Role
		want         Code
	}{
		{"clean turn", start + `{"kind":"text_delta","session":"s","text":"ok"}` + "\n" + end, agent.Reviewer, ""},
		{"no output", "", agent.Developer, ProtocolError},
		{"no start", end, agent.Developer, ProtocolError},
		{"second start", start + start, agent.Developer, ProtocolError},
		{"error before start", `{"kind":"error","code":"UNSUPPORTED_RUNTIME"}` + "\n", agent.Developer, UnsupportedRuntime},
		{"forged stop", start + `{"kind":"stop_observed","session":"s"}` + "\n", agent.Developer, ProtocolError},
		{"forged stop code", start + `{"kind":"error","session":"s","code":"STOP_UNCONFIRMED"}` + "\n", agent.Developer, ProviderError},
		{"error without code", start + `{"kind":"error","session":"s"}` + "\n", agent.Developer, ProviderError},
		{"claimed attempt", start + `{"kind":"warning","session":"s","attempt_id":"other"}` + "\n", agent.Developer, ProtocolError},
		{"other session", start + `{"kind":"warning","session":"other"}` + "\n", agent.Developer, ProtocolError},
		{"event after the end", start + end + end, agent.Developer, ProtocolError},
		{"partial last line", start + end + "{", agent.Developer, ProtocolError},
		{"two values on a line", start + `{"kind":"warning","session":"s"} {}` + "\n", agent.Developer, ProtocolError},
		{"text role ran a tool", start + `{"kind":"tool_started","session":"s"}` + "\n" + end, agent.Reviewer, ToolDenied},
		{"negative usage", start + `{"kind":"usage","session":"s","usage":{"input_tokens":-1,"output_tokens":0}}` + "\n", agent.Developer, ProtocolError},
		{"event flood", start + strings.Repeat(`{"kind":"warning","session":"s"}`+"\n", MaxEvents), agent.Developer, OutputLimit},
		{"text flood", start + strings.Repeat(`{"kind":"text_delta","session":"s","text":"`+strings.Repeat("x", 60<<10)+`"}`+"\n", 5), agent.Developer, OutputLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewCollector("attempt", tc.role, nil, nil)
			c.Consume([]byte(tc.stream))
			err := c.Finish()
			if CodeOf(err) != tc.want || (err == nil) != (tc.want == "") {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestUsageIsATotalAndUnknownStaysUnknown(t *testing.T) {
	c := NewCollector("attempt", agent.Developer, nil, nil)
	c.Consume([]byte(`{"kind":"started","session":"s"}` + "\n"))
	if c.Outcome(Stop{Confirmed: true}).Usage != nil {
		t.Fatal("missing usage was reported as a number")
	}
	c = NewCollector("attempt", agent.Developer, nil, nil)
	c.Consume([]byte(`{"kind":"started","session":"s"}` + "\n" + strings.Repeat(`{"kind":"usage","session":"s","usage":{"input_tokens":7,"output_tokens":2}}`+"\n", 2)))
	if usage := c.Outcome(Stop{Confirmed: true}).Usage; usage == nil || *usage != (Usage{InputTokens: 7, OutputTokens: 2}) {
		t.Fatalf("repeated usage was counted twice: %+v", usage)
	}
}
