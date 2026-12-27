// cli-fixture is a deterministic offline model/runtime emulator. It contains no
// network or credential code. Never use its results as real model evidence.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const source = "package credit\nfunc Total(ids []string) int { seen:=make(map[string]bool); for _,id:=range ids {seen[id]=true}; return len(seen)*100 }\n"

func main() {
	check := flag.Bool("offline-fixture-check", false, "")
	provider := flag.String("provider", "claude", "")
	developer := flag.Bool("developer", false, "")
	flag.Parse()
	if *check {
		fmt.Print("gao-offline-fixture-v1")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
	prompt := string(raw)
	if *developer {
		if os.WriteFile("credit.go", []byte(source), 0600) != nil {
			os.Exit(1)
		}
		return
	}
	var response any
	switch {
	case strings.Contains(prompt, `"role":"planner"`):
		response = map[string]any{"summary": "Count distinct fixture IDs using a set", "scope": []string{"credit.go"}}
	case strings.Contains(prompt, `"role":"test_author"`):
		response = map[string]any{"summary": "Duplicate and distinct fixture cases", "assertions": []string{"duplicate", "distinct"}}
	case strings.Contains(prompt, `"role":"reviewer"`):
		response = map[string]any{"verdict": "approved", "findings": []any{}}
	case strings.Contains(prompt, `"role":"publication_author"`):
		response = map[string]any{"title": "Fix duplicate fixture credits", "body": "Synthetic offline runtime candidate; independently checked in Docker."}
	default:
		response = map[string]any{"fixture": "ok"}
	}
	text, _ := json.Marshal(response)
	switch *provider {
	case "claude":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "result", "subtype": "success", "result": string(text), "session_id": fmt.Sprintf("fixture-%d", os.Getpid()), "usage": map[string]int{"input_tokens": 1, "output_tokens": 1}})
	case "gemini":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"response": string(text), "stats": map[string]any{"fixture": true}})
	case "codex":
		for _, event := range []any{map[string]any{"type": "thread.started", "thread_id": fmt.Sprintf("fixture-%d", os.Getpid())}, map[string]any{"type": "turn.started"}, map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": string(text)}}, map[string]any{"type": "turn.completed", "usage": map[string]int{"input_tokens": 1, "output_tokens": 1}}} {
			_ = json.NewEncoder(os.Stdout).Encode(event)
		}
	default:
		os.Exit(2)
	}
}
