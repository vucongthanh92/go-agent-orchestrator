// Package codex adapts Codex CLI exec JSONL to agent.Generator.
package codex

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"time"
)

// InstalledVersion was checked with --version and exec --help; no model call.
const InstalledVersion = "0.180.0-alpha.5.1"

func New(executor cli.Executor, pinnedVersion string) cli.Generator {
	return cli.Generator{Executor: executor, Version: pinnedVersion, Timeout: 90 * time.Second, Contract: cli.Contract{Runtime: "codex", ModelProvider: "openai", Args: func(m agent.Model) []string {
		return []string{"exec", "--json", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--no-subagents", "--no-read-memories", "--web-search", "disabled", "--sandbox", "read-only", "--skip-git-repo-check", "--model", m.ID, "-"}
	}, Decode: Decode}}
}
func Decode(raw []byte) (cli.Response, error) {
	if len(raw) > 1<<20 {
		return cli.Response{}, errors.New("Codex output limit exceeded")
	}
	var result cli.Response
	started, turn, finished := false, false, false
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
		var v struct {
			Type     string          `json:"type"`
			ThreadID string          `json:"thread_id"`
			Usage    json.RawMessage `json:"usage"`
			Item     struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
		}
		if err := cli.Object(line, &v); err != nil {
			return cli.Response{}, err
		}
		if finished {
			return cli.Response{}, errors.New("Codex events after terminal result")
		}
		switch v.Type {
		case "thread.started":
			if started || v.ThreadID == "" {
				return cli.Response{}, errors.New("invalid Codex thread")
			}
			started = true
			result.SessionID = v.ThreadID
		case "turn.started":
			if !started || turn {
				return cli.Response{}, errors.New("invalid Codex turn")
			}
			turn = true
		case "item.started", "item.updated", "item.completed":
			if !turn || (v.Item.Type != "agent_message" && v.Item.Type != "reasoning") {
				return cli.Response{}, errors.New("unexpected tool or item in Codex text-only output")
			}
			if v.Type == "item.completed" && v.Item.Type == "agent_message" {
				if result.Text != "" {
					return cli.Response{}, errors.New("multiple Codex responses")
				}
				result.Text = v.Item.Text
			}
		case "turn.completed":
			if !turn {
				return cli.Response{}, errors.New("invalid Codex completion")
			}
			finished = true
			result.Usage = v.Usage
		default:
			return cli.Response{}, errors.New("unexpected Codex event")
		}
	}
	if !finished || result.Text == "" {
		return cli.Response{}, errors.New("incomplete Codex response")
	}
	return result, nil
}
