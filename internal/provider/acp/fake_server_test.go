package acp

import (
	"bufio"
	"encoding/json"
	"io"
	"testing"
)

// fakeServer is a scripted ACP agent. Each test supplies the turn.
type fakeServer struct {
	t   *testing.T
	in  *bufio.Scanner
	out io.WriteCloser
	// version and session override the normal handshake answers.
	version int
	session string
	// turn runs after session/prompt arrives. id is the prompt request ID.
	turn func(s *fakeServer, id int)
}

type rpc struct {
	ID     *int            `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct{ Code int }
}

// next returns false when the client has gone away.
func (s *fakeServer) next() (rpc, bool) {
	if !s.in.Scan() {
		return rpc{}, false
	}
	var m rpc
	if err := json.Unmarshal(s.in.Bytes(), &m); err != nil {
		s.t.Errorf("client sent invalid JSON: %v", err)
		return rpc{}, false
	}
	return m, true
}

func (s *fakeServer) raw(text string) { _, _ = io.WriteString(s.out, text) }

func (s *fakeServer) send(value map[string]any) {
	value["jsonrpc"] = "2.0"
	raw, _ := json.Marshal(value)
	s.raw(string(raw) + "\n")
}

func (s *fakeServer) reply(id int, result any) { s.send(map[string]any{"id": id, "result": result}) }

func (s *fakeServer) update(session string, update map[string]any) {
	s.send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": session, "update": update}})
}

func (s *fakeServer) say(text string) {
	s.update(s.session, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}})
}

func (s *fakeServer) ask(id int, kind string, options ...map[string]string) rpc {
	s.send(map[string]any{"id": id, "method": "session/request_permission", "params": map[string]any{
		"sessionId": s.session, "toolCall": map[string]string{"toolCallId": "call", "kind": kind}, "options": options}})
	m, _ := s.next()
	return m
}

func (s *fakeServer) serve() {
	defer s.out.Close()
	for {
		m, ok := s.next()
		if !ok {
			return
		}
		switch m.Method {
		case "initialize":
			s.reply(*m.ID, map[string]any{"protocolVersion": s.version})
		case "session/new":
			s.reply(*m.ID, map[string]any{"sessionId": s.session})
		case "session/prompt":
			s.turn(s, *m.ID)
			return
		default:
			s.t.Errorf("unexpected client method %q", m.Method)
			return
		}
	}
}
