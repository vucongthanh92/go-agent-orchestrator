//go:build darwin || linux

package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/claude"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func nativeFixture(t *testing.T, body string) (cli.Generator, cli.Native, string) {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "controlled-cli")
	g := claude.New(nil, "fixture-version")
	help := strings.Join(g.Contract.ArgsModel("fixture-model"), " ")
	script := "#!/bin/sh\ncase \"$1\" in\n --version) printf fixture-version; exit;;\n --help) printf '%s' '" + help + "'; exit;;\nesac\n" + body
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	native := cli.Native{Binary: binary, Version: g.Version, Root: filepath.Join(dir, "journal"), Contract: g.Contract}
	g.Executor = native
	return g, native, dir
}
func TestNativePrivateHomeAndCommandBoundary(t *testing.T) {
	t.Setenv("DATABASE_URL", "synthetic-do-not-inherit")
	g, n, dir := nativeFixture(t, "[ -z \"$DATABASE_URL\" ] || exit 9\ncat >/dev/null\nprintf '%s' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"fixture\",\"session_id\":\"fixture-session\"}'\n")
	result, err := g.Generate(t.Context(), agent.Profile{Model: agent.Model{ProviderID: "anthropic", ID: "fixture-model"}}, "private synthetic prompt")
	if err != nil || !result.Stopped || result.Text != "fixture" {
		t.Fatal("native fixture failed", err, result.Stopped)
	}
	entries, _ := os.ReadDir(n.Root)
	count := 0
	for _, entry := range entries {
		raw, err := os.ReadFile(filepath.Join(n.Root, entry.Name(), "process.json"))
		if err != nil {
			continue
		}
		count++
		if strings.Contains(string(raw), "synthetic prompt") {
			t.Fatal("prompt persisted")
		}
		var j struct{ Status string }
		if json.Unmarshal(raw, &j) != nil || j.Status != "STOPPED" {
			t.Fatal("missing stop journal")
		}
		if _, err := os.Stat(filepath.Join(n.Root, entry.Name(), "home")); !os.IsNotExist(err) {
			t.Fatal("credential home retained after stop")
		}
	}
	if count != 1 {
		t.Fatal("expected exactly one request journal", count, dir)
	}
	args := append(g.Contract.ArgsModel("fixture-model"), "--dangerously-skip-permissions")
	_, err = n.Execute(t.Context(), cli.Command{Requirement: cli.Requirement{Runtime: "claude", Version: g.Version, TextOnly: true, IsolatedCredentials: true}, Args: args, Stdin: "fixture", MaxOutput: 1024})
	if err == nil {
		t.Fatal("native command widened tool rights")
	}
}
func TestNativeCancellationAndNoLateWrite(t *testing.T) {
	g, _, dir := nativeFixture(t, "(sleep 0.2; echo bad > marker) &\nwait\n")
	g.Timeout = 30 * time.Millisecond
	result, err := g.Generate(t.Context(), agent.Profile{Model: agent.Model{ProviderID: "anthropic", ID: "fixture-model"}}, "fixture")
	if err == nil {
		t.Fatal("cancelled request succeeded")
	}
	if !result.Stopped && !errors.Is(err, cli.ErrStopUnconfirmed) {
		t.Fatal("unknown stop lost quarantine")
	}
	time.Sleep(300 * time.Millisecond)
	_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr == nil && entry.Name() == "marker" {
			t.Error("cancelled descendant wrote later")
		}
		return nil
	})
}
func TestCodexNativeDoesNotAssumeReadOnlyMeansTextOnly(t *testing.T) {
	g := codex.New(nil, "fixture-version")
	n := cli.Native{Binary: "/not/launched", Version: g.Version, Root: t.TempDir(), Contract: g.Contract}
	if err := n.Preflight(context.Background(), cli.Requirement{Runtime: "codex", Version: g.Version, TextOnly: true, IsolatedCredentials: true}); !errors.Is(err, cli.ErrUnavailable) {
		t.Fatal("unsafe native Codex enabled")
	}
}
