// Package gemini adapts Gemini CLI headless JSON to agent.Generator.
package gemini

import (
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"time"
)

func New(executor cli.Executor, pinnedVersion string) cli.Generator {
	return cli.Generator{Executor: executor, Version: pinnedVersion, Timeout: 90 * time.Second, Contract: cli.Contract{Runtime: "gemini", ModelProvider: "google", Args: func(m agent.Model) []string { return []string{"--output-format", "json", "--model", m.ID} }, Settings: map[string]string{".gemini/settings.json": `{"tools":{"core":[]},"mcpServers":{},"hooks":{},"privacy":{"usageStatisticsEnabled":false}}`}, Decode: Decode}}
}
func Decode(raw []byte) (cli.Response, error) {
	var v struct {
		Response string          `json:"response"`
		Stats    json.RawMessage `json:"stats"`
		Error    json.RawMessage `json:"error"`
	}
	if err := cli.Object(raw, &v); err != nil {
		return cli.Response{}, err
	}
	if len(v.Error) > 0 && string(v.Error) != "null" {
		return cli.Response{}, errors.New("Gemini CLI returned an error")
	}
	// JSON mode does not promise a native session ID. Never fabricate one.
	return cli.Response{Text: v.Response, Usage: v.Stats}, nil
}
