//go:build darwin || linux

// Command agent-bridge runs inside a runtime image. It drives one agent turn
// over the agent's own protocol and writes normalized events to stdout.
package main

import (
	"context"
	"encoding/base64"
	"flag"
	"os"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
)

func main() {
	report := agentruntime.NewReporter(os.Stdout)
	if err := run(report); err != nil {
		_ = report.Fail(err)
		os.Exit(1)
	}
}

func run(report *agentruntime.Reporter) error {
	var server codex.AppServer
	runtime := flag.String("runtime", "", "agent runtime (codex-app-server)")
	role := flag.String("role", "", "workflow role")
	prompt := flag.String("prompt-base64", "", "approved prompt")
	timeout := flag.Duration("timeout", 0, "turn deadline")
	flag.StringVar(&server.Binary, "binary", "", "absolute agent binary path")
	flag.StringVar(&server.Version, "version", "", "pinned agent version")
	flag.StringVar(&server.Model, "model", "", "model ID")
	flag.StringVar(&server.Endpoint, "endpoint", "", "loopback model endpoint")
	flag.StringVar(&server.Workspace, "workspace", "/workspace", "staging workspace")
	flag.Parse()
	text, err := base64.StdEncoding.DecodeString(*prompt)
	if *runtime != "codex-app-server" || err != nil || *timeout <= 0 || *timeout > 10*time.Minute {
		return agentruntime.Fail(agentruntime.UnsupportedRuntime, "unsupported bridge configuration")
	}
	server.Role, server.Prompt = agent.Role(*role), string(text)
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	return server.Run(ctx, report)
}
