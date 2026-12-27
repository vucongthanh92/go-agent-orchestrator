// cli-probe defaults to a no-model preflight. --live explicitly submits one
// bounded synthetic text-only request; it does not run the task worker.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/claude"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/gemini"
	"os"
	"time"
)

func main() {
	runtime := flag.String("runtime", "claude", "")
	binary := flag.String("binary", "", "")
	version := flag.String("version", "", "")
	root := flag.String("state-dir", "", "private absolute journal directory")
	model := flag.String("model", "", "explicit low-cost model for --live")
	keychain := flag.Bool("claude-keychain", false, "reuse the existing macOS Claude access token without exporting refresh tokens or changing login")
	live := flag.Bool("live", false, "explicitly submit one potentially billed synthetic request")
	credentials := flag.String("credential-files", "", "private JSON map of allowed credential destination to absolute source filename")
	flag.Parse()
	var g cli.Generator
	switch *runtime {
	case "claude":
		g = claude.New(nil, *version)
	case "codex":
		g = codex.New(nil, *version)
	case "gemini":
		g = gemini.New(nil, *version)
	default:
		fmt.Fprintln(os.Stderr, "unsupported runtime")
		os.Exit(2)
	}
	mappings := map[string]string{}
	if *credentials != "" {
		raw, err := os.ReadFile(*credentials)
		if err != nil || len(raw) > 16<<10 || json.Unmarshal(raw, &mappings) != nil {
			fmt.Fprintln(os.Stderr, "invalid private credential map")
			os.Exit(2)
		}
	}
	g.Executor = cli.Native{Binary: *binary, Version: *version, Root: *root, Contract: g.Contract, Credentials: mappings, ClaudeKeychain: *keychain}
	g.Timeout = 20 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := g.Preflight(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !*live {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ready": true, "model_called": false, "runtime": *runtime, "version": *version})
		return
	}
	provider := map[string]string{"claude": "anthropic", "codex": "openai", "gemini": "google"}[*runtime]
	r, err := g.Generate(ctx, agent.Profile{ID: "connectivity-probe", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: provider, ID: *model}}, `Return exactly {"probe":"ok"}. Do not use tools, inspect files, or perform other work.`)
	if err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"success": false, "stopped": r.Stopped, "runtime": *runtime})
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var response struct {
		Probe string `json:"probe"`
	}
	if json.Unmarshal([]byte(r.Text), &response) != nil || response.Probe != "ok" {
		fmt.Fprintln(os.Stderr, "invalid synthetic probe response")
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"success": true, "stopped": r.Stopped, "runtime": *runtime, "session_id": r.SessionID, "probe": "ok"})
}
