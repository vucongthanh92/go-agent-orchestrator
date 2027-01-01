package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
)

func endTurn(s *fakeServer, id int) { s.reply(id, map[string]string{"stopReason": "end_turn"}) }

// play runs one turn and passes its lines through the host collector, so the
// client is tested against the rules that production applies.
func play(t *testing.T, ctx context.Context, role agent.Role, cfg Config, server *fakeServer) ([]agentruntime.Event, string, error) {
	t.Helper()
	fromClient, toServer := io.Pipe()
	fromServer, toClient := io.Pipe()
	server.t, server.in, server.out = t, bufio.NewScanner(fromClient), toClient
	if server.version == 0 {
		server.version = ProtocolVersion
	}
	if server.session == "" {
		server.session = "session-1"
	}
	finished := make(chan struct{})
	go func() { defer close(finished); server.serve() }()
	if cfg.Workspace == "" {
		cfg.Workspace = "/workspace"
	}
	cfg.Prompt = "fixture"
	cfg.CancelGrace = 200 * time.Millisecond
	var lines bytes.Buffer
	report := agentruntime.NewReporter(&lines)
	err := Run(ctx, fromServer, toServer, cfg, report)
	if err != nil {
		_ = report.Fail(err)
	}
	_ = toServer.Close()
	_ = fromServer.Close()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("fake server did not finish")
	}
	collector := agentruntime.NewCollector("attempt", role, nil, nil)
	collector.Consume(lines.Bytes())
	outcome := collector.Outcome(agentruntime.Stop{})
	return outcome.Events, collector.Text(), collector.Finish()
}

func kinds(events []agentruntime.Event) (result []agentruntime.Kind) {
	for _, event := range events {
		result = append(result, event.Kind)
	}
	return result
}

func TestTurnReportsTextAndTools(t *testing.T) {
	long := strings.Repeat("é<", 20<<10) // must survive line splitting and escaping
	events, text, err := play(t, t.Context(), agent.Developer, Config{}, &fakeServer{turn: func(s *fakeServer, id int) {
		s.update(s.session, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "1", "kind": "edit", "title": "x", "content": []any{}})
		s.update(s.session, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "1", "status": "completed"})
		s.update(s.session, map[string]any{"sessionUpdate": "future_update", "content": 3})
		s.send(map[string]any{"method": "_vendor/extension", "params": 1})
		s.say(long)
		endTurn(s, id)
	}})
	if err != nil || text != long {
		t.Fatalf("turn failed or text changed: %v, %d bytes", err, len(text))
	}
	want := []agentruntime.Kind{agentruntime.Started, agentruntime.ToolRequested, agentruntime.ToolStarted, agentruntime.ToolFinished, agentruntime.TextDelta}
	if got := kinds(events); !slices.Equal(got[:5], want) || got[len(got)-1] != agentruntime.TurnFinished {
		t.Fatalf("unexpected events: %v", got)
	}
}

func TestPermissionPolicy(t *testing.T) {
	once, always := map[string]string{"optionId": "once", "kind": "allow_once"}, map[string]string{"optionId": "always", "kind": "allow_always"}
	reject := map[string]string{"optionId": "no", "kind": "reject_once"}
	edits := func(kind string) bool { return kind == "edit" }
	for _, tc := range []struct {
		name, kind, outcome, option string
		allow                       func(string) bool
		options                     []map[string]string
		denied                      bool
	}{
		{"allowed once", "edit", "selected", "once", edits, []map[string]string{always, once, reject}, false},
		{"kind not in policy", "execute", "selected", "no", edits, []map[string]string{once, reject}, true},
		{"no policy", "edit", "selected", "no", nil, []map[string]string{once, reject}, true},
		{"only a permanent grant is offered", "edit", "cancelled", "", edits, []map[string]string{always}, true},
		{"nothing to reject with", "execute", "cancelled", "", edits, []map[string]string{once}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var answer struct {
				Outcome struct{ Outcome, OptionID string }
			}
			events, _, err := play(t, t.Context(), agent.Developer, Config{Allow: tc.allow}, &fakeServer{turn: func(s *fakeServer, id int) {
				_ = json.Unmarshal(s.ask(90, tc.kind, tc.options...).Result, &answer)
				endTurn(s, id)
			}})
			if err != nil || answer.Outcome.Outcome != tc.outcome || answer.Outcome.OptionID != tc.option {
				t.Fatalf("unexpected answer %+v: %v", answer, err)
			}
			if slices.Contains(kinds(events), agentruntime.ToolRefused) != tc.denied {
				t.Fatalf("denial not reported correctly: %v", kinds(events))
			}
		})
	}
}

func TestUndeclaredClientMethodsAreRefused(t *testing.T) {
	for _, method := range []string{"fs/read_text_file", "fs/write_text_file", "terminal/create"} {
		var code int
		_, _, err := play(t, t.Context(), agent.Developer, Config{}, &fakeServer{turn: func(s *fakeServer, id int) {
			s.send(map[string]any{"id": 91, "method": method, "params": map[string]string{"sessionId": s.session, "path": "/etc/passwd"}})
			if m, ok := s.next(); ok && m.Error != nil {
				code = m.Error.Code
			}
			endTurn(s, id)
		}})
		if err != nil || code != -32601 {
			t.Errorf("%s: code %d, %v", method, code, err)
		}
	}
}

func TestProtocolFailuresAreClassified(t *testing.T) {
	// Most scripts end the turn normally, so only the tested rule can fail it.
	for _, tc := range []struct {
		name   string
		role   agent.Role
		server fakeServer
		want   agentruntime.Code
	}{
		{"other protocol version", agent.Developer, fakeServer{version: 2}, agentruntime.UnsupportedRuntime},
		{"malformed frame", agent.Developer, fakeServer{turn: func(s *fakeServer, id int) { s.raw("{broken\n"); endTurn(s, id) }}, agentruntime.ProtocolError},
		{"missing version", agent.Developer, fakeServer{turn: func(s *fakeServer, _ int) { s.raw(`{"id":3,"result":{"stopReason":"end_turn"}}` + "\n") }}, agentruntime.ProtocolError},
		{"oversized frame", agent.Developer, fakeServer{turn: func(s *fakeServer, _ int) { s.raw(strings.Repeat("x", 2<<20)) }}, agentruntime.OutputLimit},
		{"truncated stream", agent.Developer, fakeServer{turn: func(s *fakeServer, _ int) { s.raw(`{"jsonrpc":"2.0","id":3`) }}, agentruntime.ProtocolError},
		{"lost response", agent.Developer, fakeServer{turn: func(s *fakeServer, _ int) { s.say("done") }}, agentruntime.ProtocolError},
		{"unknown response", agent.Developer, fakeServer{turn: func(s *fakeServer, id int) { s.reply(77, map[string]any{}); endTurn(s, id) }}, agentruntime.ProtocolError},
		{"repeated response", agent.Developer, fakeServer{turn: func(s *fakeServer, id int) { s.reply(2, map[string]any{}); endTurn(s, id) }}, agentruntime.ProtocolError},
		{"error response", agent.Developer, fakeServer{turn: func(s *fakeServer, id int) {
			s.send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "synthetic"}})
		}}, agentruntime.ProviderError},
		{"refusal is not success", agent.Developer, fakeServer{turn: func(s *fakeServer, id int) { s.reply(id, map[string]string{"stopReason": "refusal"}) }}, agentruntime.ProviderError},
		{"other session", agent.Developer, fakeServer{turn: func(s *fakeServer, id int) {
			s.update("session-2", map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "leak"}})
			endTurn(s, id)
		}}, agentruntime.ProtocolError},
		{"text role runs a tool", agent.Reviewer, fakeServer{turn: func(s *fakeServer, id int) {
			s.update(s.session, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "1", "status": "in_progress"})
			endTurn(s, id)
		}}, agentruntime.ToolDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := play(t, t.Context(), tc.role, Config{}, &tc.server); agentruntime.CodeOf(err) != tc.want {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestCancelAndBlockedStream(t *testing.T) {
	for _, acknowledges := range []bool{true, false} {
		cancelled := false
		ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer stop()
		events, _, err := play(t, ctx, agent.Developer, Config{}, &fakeServer{turn: func(s *fakeServer, id int) {
			m, ok := s.next() // blocks: the agent is silent until the client cancels
			cancelled = ok && m.Method == "session/cancel"
			if acknowledges {
				s.reply(id, map[string]string{"stopReason": "cancelled"})
				return
			}
			s.next() // stay silent until the client closes the stream
		}})
		if !cancelled || agentruntime.CodeOf(err) != agentruntime.Timeout || !slices.Contains(kinds(events), agentruntime.CancelRequested) {
			t.Fatalf("acknowledges=%t cancelled=%t events=%v err=%v", acknowledges, cancelled, kinds(events), err)
		}
	}
}
