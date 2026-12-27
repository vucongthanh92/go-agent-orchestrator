// Package claude adapts Claude Code print-mode JSON to agent.Generator.
package claude

import (
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"time"
)

func New(executor cli.Executor, pinnedVersion string) cli.Generator {
	return cli.Generator{Executor: executor, Version: pinnedVersion, Timeout: 90 * time.Second, Contract: cli.Contract{Runtime: "claude", ModelProvider: "anthropic", Args: func(m agent.Model) []string {
		return []string{"--restricted", "--safe-mode", "--disable-slash-commands", "--effort", "low", "--permission-prompts", "none", "--print", "--output-format", "json", "--model", m.ID, "--tools", "", "--disallowedTools", "*", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--setting-sources", "", "--no-session-persistence"}
	}, Decode: Decode}}
}
func Decode(raw []byte) (cli.Response, error) {
	var v struct {
		Type              string            `json:"type"`
		Subtype           string            `json:"subtype"`
		IsError           bool              `json:"is_error"`
		Result            string            `json:"result"`
		SessionID         string            `json:"session_id"`
		Usage             json.RawMessage   `json:"usage"`
		PermissionDenials []json.RawMessage `json:"permission_denials"`
	}
	if err := cli.Object(raw, &v); err != nil {
		return cli.Response{}, err
	}
	if v.Type != "result" || v.Subtype != "success" || v.IsError || len(v.PermissionDenials) > 0 {
		return cli.Response{}, errors.New("Claude Code did not return a tool-free successful result")
	}
	return cli.Response{Text: v.Result, SessionID: v.SessionID, Usage: v.Usage}, nil
}
