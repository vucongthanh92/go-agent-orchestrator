// Package offlinefixture is a synthetic Responses server for offline Codex
// runs. It replays a fixed script and never contacts a provider. It must not be
// part of an image used with a real account.
package offlinefixture

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
)

const Model = "fixture-model"

// Script is the whole behavior of the synthetic model.
type Script struct {
	// Commands are sent as shell tool calls, one per request.
	Commands []string `json:"commands,omitempty"`
	// Hold sends this text after the commands, then blocks the request.
	Hold string `json:"hold,omitempty"`
	// Fail answers every request with an HTTP error.
	Fail bool `json:"fail,omitempty"`
}

// Report is the final assistant text. It states what the server observed, such
// as the tool catalog that Codex really sent to the model.
type Report struct {
	Tools   []string `json:"tools"`
	Refused int      `json:"refused"`
}

type Server struct {
	Script Script

	mu     sync.Mutex
	calls  int
	report Report
}

type request struct {
	Model string                        `json:"model"`
	Tools []struct{ Name, Type string } `json:"tools"`
	Input []struct {
		Type   string          `json:"type"`
		Output json.RawMessage `json:"output"`
	} `json:"input"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body request
	if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "" ||
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body) != nil || body.Model != Model {
		http.Error(w, "unexpected route, credential, model or payload", http.StatusBadRequest)
		return
	}
	if s.Script.Fail {
		http.Error(w, "synthetic provider failure", http.StatusInternalServerError)
		return
	}
	call, report := s.observe(body)
	if call > len(s.Script.Commands)+1 {
		http.Error(w, "unexpected extra request", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	event := func(kind string, fields map[string]any) {
		fields["type"] = kind
		raw, _ := json.Marshal(fields)
		fmt.Fprintf(w, "data: %s\n\n", raw)
	}
	id := fmt.Sprintf("resp_fixture_%d", call)
	event("response.created", map[string]any{"response": map[string]string{"id": id}})
	var item map[string]any
	if call <= len(s.Script.Commands) {
		item = toolCall(call, report.Tools, s.Script.Commands[call-1])
		event("response.output_item.added", map[string]any{"item": item})
	} else {
		text := s.Script.Hold
		if text == "" {
			raw, _ := json.Marshal(report)
			text = string(raw)
		}
		message := func(content ...map[string]string) map[string]any {
			return map[string]any{"type": "message", "id": "msg_fixture", "role": "assistant", "content": append([]map[string]string{}, content...)}
		}
		event("response.output_item.added", map[string]any{"item": message()})
		event("response.output_text.delta", map[string]any{"item_id": "msg_fixture", "output_index": 0, "content_index": 0, "delta": text})
		if s.Script.Hold != "" {
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		item = message(map[string]string{"type": "output_text", "text": text})
	}
	event("response.output_item.done", map[string]any{"item": item})
	event("response.completed", map[string]any{"response": map[string]any{"id": id, "usage": map[string]int{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
}

func (s *Server) observe(body request) (int, Report) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	for _, tool := range body.Tools {
		name := tool.Name
		if name == "" {
			name = tool.Type
		}
		if !slices.Contains(s.report.Tools, name) {
			s.report.Tools = append(s.report.Tools, name)
		}
	}
	s.report.Refused = 0
	for _, input := range body.Input {
		if input.Type == "function_call_output" && strings.Contains(string(input.Output), "unsupported call") {
			s.report.Refused++
		}
	}
	report := s.report
	report.Tools = append([]string{}, report.Tools...)
	return s.calls, report
}

// toolCall uses an advertised shell tool. Without one it still sends the call,
// which is how a Text role is tested against an injected tool request.
func toolCall(call int, tools []string, command string) map[string]any {
	name, key := "exec_command", "cmd"
	if slices.Contains(tools, "shell_command") {
		name, key = "shell_command", "command"
	}
	arguments, _ := json.Marshal(map[string]string{key: command})
	return map[string]any{"type": "function_call", "id": fmt.Sprintf("fc_fixture_%d", call), "call_id": fmt.Sprintf("call_fixture_%d", call),
		"name": name, "arguments": string(arguments)}
}
