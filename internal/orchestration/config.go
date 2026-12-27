package orchestration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/claude"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/codex"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/gemini"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/opencode"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/routing"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
	"io"
	"os"
	"path/filepath"
	"time"
)

type NativeConfig struct {
	ClaudeKeychain bool              `json:"claude_keychain,omitempty"`
	CredentialHome string            `json:"credential_home,omitempty"`
	Binary         string            `json:"binary"`
	Version        string            `json:"version"`
	Credentials    map[string]string `json:"credential_files"`
}
type DeveloperConfig struct {
	Version string            `json:"version"`
	Argv    []string          `json:"argv"`
	Files   map[string]string `json:"files"`
}
type AssignedConfig struct {
	Profiles             []routing.Profile          `json:"profiles"`
	Runtimes             map[string]NativeConfig    `json:"runtimes"`
	OfflineFixtureBinary string                     `json:"offline_fixture_binary,omitempty"`
	Developers           map[string]DeveloperConfig `json:"developers"`
}

func LoadAssigned(path string) (AssignedConfig, error) {
	var config AssignedConfig
	f, err := os.Open(path)
	if err != nil {
		return config, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return config, errors.New("assigned CLI configuration too large")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&config) != nil || d.Decode(new(any)) != io.EOF {
		return config, errors.New("invalid assigned CLI configuration")
	}
	return config, nil
}
func BuildAssigned(config AssignedConfig, root, docker, image string) (func(context.Context, agent.PlanSnapshot) (workflow.LiveFixture, error), *sandbox.Manager, error) {
	if !filepath.IsAbs(root) {
		return nil, nil, errors.New("private absolute assigned state root required")
	}
	manager, err := sandbox.New(filepath.Join(root, "sandboxes"), docker, image, sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute})
	if err != nil {
		return nil, nil, err
	}
	backends := map[string]routing.Backend{}
	developers := map[string]routing.Developer{}
	for id, cfg := range config.Runtimes {
		var g cli.Generator
		switch id {
		case "opencode":
			if config.OfflineFixtureBinary != "" {
				return nil, nil, errors.New("offline fixture configuration cannot launch native OpenCode")
			}
			if cfg.Version != "opencode v"+opencode.Version {
				return nil, nil, errors.New("unsupported OpenCode pin")
			}
			allowed := map[agent.Profile]bool{}
			for _, p := range config.Profiles {
				for _, binding := range p.Providers {
					if binding.Runtime == "opencode" {
						allowed[agent.Profile{ID: p.ID, Mode: p.Mode, Priority: p.Priority, Model: binding.Model}] = true
					}
				}
			}
			generator := opencode.Generator{Binary: cfg.Binary, CredentialHome: cfg.CredentialHome, Timeout: 90 * time.Second, AuthorizeProfile: func(p agent.Profile) bool { return allowed[p] }}
			raw, _ := json.Marshal(cfg)
			sum := sha256.Sum256(raw)
			backends[id] = routing.Backend{ConfigDigest: hex.EncodeToString(sum[:]), Version: cfg.Version, Generator: generator, Ready: generator.Preflight}
			continue
		case "claude":
			g = claude.New(nil, cfg.Version)
		case "codex":
			g = codex.New(nil, cfg.Version)
		case "gemini":
			g = gemini.New(nil, cfg.Version)
		default:
			return nil, nil, errors.New("unknown native runtime")
		}
		if config.OfflineFixtureBinary != "" {
			if cfg.Version != "fixture-only" || len(cfg.Credentials) != 0 || cfg.ClaudeKeychain || cfg.CredentialHome != "" {
				return nil, nil, errors.New("offline fixture cannot use accounts")
			}
			g.Executor = cli.ProcessFixture{Binary: config.OfflineFixtureBinary, Root: filepath.Join(root, "cli-fixtures")}
		} else {
			g.Executor = cli.Native{Binary: cfg.Binary, Version: cfg.Version, Root: filepath.Join(root, "native", id), Contract: g.Contract, Credentials: cfg.Credentials, ClaudeKeychain: cfg.ClaudeKeychain}
		}
		configuration, _ := json.Marshal([]any{cfg, g.Contract.ArgsModel("configured-model"), g.Contract.Settings})
		hash := sha256.Sum256(configuration)
		b := routing.Backend{ConfigDigest: hex.EncodeToString(hash[:]), Version: cfg.Version, Generator: g, Ready: g.Preflight}
		if cfg, ok := config.Developers[id]; ok {
			if len(cfg.Files) > 32 {
				return nil, nil, errors.New("too many developer support files")
			}
			total := 0
			files := workflow.LiveDeveloperBaseFiles()
			for name, path := range cfg.Files {
				if !filepath.IsLocal(name) || name == "credit.go" || name == "go.mod" || name == "task-prompt.txt" || !filepath.IsAbs(path) {
					return nil, nil, errors.New("invalid trusted developer support file")
				}
				file, err := os.Open(path)
				if err != nil {
					return nil, nil, errors.New("developer support file unavailable")
				}
				body, err := io.ReadAll(io.LimitReader(file, (8<<20)+1))
				_ = file.Close()
				total += len(body)
				if err != nil || total > 8<<20 {
					return nil, nil, errors.New("developer support file unavailable")
				}
				files[name] = body
			}
			developers[id] = runner.AssignedDeveloper{Executor: manager, Files: files, Argv: cfg.Argv}
			spec, _ := json.Marshal([]any{cfg.Version, image, cfg.Argv, files})
			sum := sha256.Sum256(spec)
			b.RuntimeVersion = cfg.Version + "/" + image + "/" + hex.EncodeToString(sum[:])
		}
		backends[id] = b
	}
	router, err := routing.New(config.Profiles, backends)
	if err != nil {
		return nil, nil, err
	}
	return AssignedFactory(router, developers, image), manager, nil
}
