//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Native executes pinned text-only CLIs in a private credential home, never the
// repository. Codex is blocked until an enforceable all-tools-denied contract is
// verified; read-only alone is insufficient. Developer runs use Docker instead.
type Native struct {
	Binary, Version, Root string
	Contract              Contract
	// Destination names are fixed by the runtime. No ambient HOME or env is inherited.
	Credentials    map[string]string
	ClaudeKeychain bool
}

func (n Native) validate() error {
	if !filepath.IsAbs(n.Binary) || !filepath.IsAbs(n.Root) || n.Version == "" || n.Contract.Args == nil {
		return errors.New("invalid native CLI configuration")
	}
	if n.ClaudeKeychain && n.Contract.Runtime != "claude" {
		return errors.New("keychain bridge is Claude-only")
	}
	if n.Contract.Runtime != "claude" && n.Contract.Runtime != "gemini" {
		return ErrUnavailable
	}
	allowed := map[string]map[string]bool{"claude": {".claude/.credentials.json": true, ".claude.json": true}, "gemini": {".gemini/oauth_creds.json": true}}
	for dest, source := range n.Credentials {
		if !allowed[n.Contract.Runtime][dest] || !filepath.IsAbs(source) {
			return errors.New("unsupported CLI credential mapping")
		}
	}
	if err := os.MkdirAll(n.Root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(n.Root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("native CLI journal root must be private")
	}
	return nil
}
func (n Native) Preflight(ctx context.Context, r Requirement) error {
	if err := n.validate(); err != nil {
		return err
	}
	if r.Runtime != n.Contract.Runtime || r.Version != n.Version || !r.TextOnly || !r.IsolatedCredentials {
		return errors.New("native requirement mismatch")
	}
	if _, err := os.Stat(n.Binary); err != nil {
		return ErrUnavailable
	}
	dir, err := os.MkdirTemp(n.Root, "check-")
	if err != nil {
		return err
	}
	clean := true
	defer func() {
		if clean {
			_ = os.RemoveAll(dir)
		}
	}()
	out, stopped, err := runNative(ctx, n.Binary, dir, []string{"--version"}, n.env(dir), "", 4096, func(pid int) error {
		return saveNative(filepath.Join(dir, "process.json"), nativeJournal{Runtime: r.Runtime, Version: r.Version, Status: "PREFLIGHT", PID: pid})
	})
	if !stopped {
		clean = false
		return ErrStopUnconfirmed
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(out)) != n.Version {
		return errors.New("native CLI version mismatch")
	}
	help, confirmed, err := runNative(ctx, n.Binary, dir, []string{"--help"}, n.env(dir), "", 64<<10, func(pid int) error {
		return saveNative(filepath.Join(dir, "process.json"), nativeJournal{Runtime: r.Runtime, Version: r.Version, Status: "PREFLIGHT", PID: pid})
	})
	if !confirmed {
		clean = false
		return ErrStopUnconfirmed
	}
	if err != nil {
		return err
	}
	for _, arg := range n.Contract.ArgsModel("fixture-model") {
		if strings.HasPrefix(arg, "--") && !bytes.Contains(help, []byte(arg)) {
			return errors.New("native CLI missing required flag")
		}
	}
	return nil
}
func (n Native) env(home string) []string {
	env := []string{"HOME=" + home, "PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin", "NO_COLOR=1"}
	if n.Contract.Runtime == "gemini" {
		env = append(env, "GEMINI_CLI_SYSTEM_SETTINGS_PATH="+filepath.Join(home, ".gemini/settings.json"), "GEMINI_CLI_SYSTEM_DEFAULTS_PATH="+filepath.Join(home, ".gemini/settings.json"))
	}
	return env
}

type nativeJournal struct {
	Runtime, Version, Status string
	PID                      int
}

func saveNative(path string, j nativeJournal) error {
	raw, _ := json.Marshal(j)
	if err := os.WriteFile(path+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func (n Native) Execute(ctx context.Context, c Command) (Result, error) {
	if err := n.Preflight(ctx, c.Requirement); err != nil {
		return Result{Stopped: !errors.Is(err, ErrStopUnconfirmed)}, err
	}
	if len(c.Stdin) > 64<<10 || c.MaxOutput < 1 || c.MaxOutput > 1<<20 {
		return Result{Stopped: true}, errors.New("invalid native request limits")
	}
	model := ""
	for i, arg := range c.Args {
		if arg == "--model" && i+1 < len(c.Args) {
			model = c.Args[i+1]
		}
	}
	if !Identifier(model) || !slices.Equal(c.Args, n.Contract.ArgsModel(model)) || !maps.Equal(c.Settings, n.Contract.Settings) {
		return Result{Stopped: true}, errors.New("native command differs from tool-denied contract")
	}
	key := make([]byte, 16)
	if _, err := rand.Read(key); err != nil {
		return Result{Stopped: true}, err
	}
	dir := filepath.Join(n.Root, hex.EncodeToString(key))
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		return Result{Stopped: true}, err
	}
	safeCleanup := true
	defer func() {
		if safeCleanup {
			_ = os.RemoveAll(home)
		}
	}()
	j := nativeJournal{Runtime: c.Requirement.Runtime, Version: c.Requirement.Version, Status: "PREPARED"}
	journal := filepath.Join(dir, "process.json")
	if err := saveNative(journal, j); err != nil {
		return Result{Stopped: true}, err
	}
	// Only copy explicitly configured credential files. Never persist prompts/output.
	for dest, source := range n.Credentials {
		f, err := os.Open(source)
		if err != nil {
			return Result{Stopped: true}, errors.New("CLI credential unavailable")
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		count := len(raw)
		_ = f.Close()
		if readErr != nil || count > 1<<20 {
			return Result{Stopped: true}, errors.New("CLI credential unavailable")
		}
		target := filepath.Join(home, dest)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return Result{Stopped: true}, err
		}
		if err := os.WriteFile(target, raw[:count], 0600); err != nil {
			return Result{Stopped: true}, err
		}
	}
	for name, body := range c.Settings {
		if !filepath.IsLocal(name) {
			return Result{Stopped: true}, errors.New("invalid settings path")
		}
		target := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return Result{Stopped: true}, err
		}
		if err := os.WriteFile(target, []byte(body), 0600); err != nil {
			return Result{Stopped: true}, err
		}
	}
	env := n.env(home)
	if n.ClaudeKeychain {
		token, err := claudeAccessToken(ctx)
		if err != nil {
			return Result{Stopped: true}, err
		}
		env = append(env, "CLAUDE_CODE_OAUTH_TOKEN="+token)
	}
	out, stopped, err := runNative(ctx, n.Binary, home, c.Args, env, c.Stdin, c.MaxOutput, func(pid int) error { j.PID = pid; j.Status = "STARTED"; return saveNative(journal, j) })
	safeCleanup = stopped
	j.Status = "STOPPED"
	if !stopped {
		j.Status = "QUARANTINED"
	}
	recordErr := saveNative(journal, j)
	if stopped {
		_ = os.RemoveAll(home)
	}
	return Result{Stdout: out, Stopped: stopped}, errors.Join(err, recordErr)
}

// ArgsModel rebuilds a contract command; callers cannot inject additional flags.
func (c Contract) ArgsModel(id string) []string { return c.Args(modelFor(c.ModelProvider, id)) }

func modelFor(provider, id string) agent.Model { return agent.Model{ProviderID: provider, ID: id} }
