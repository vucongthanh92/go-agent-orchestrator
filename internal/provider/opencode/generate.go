//go:build darwin || linux

package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

// Generator uses a tool-denied, bounded OpenCode 2.5.1 CLI session.
// This trusted credential-holder never executes generated code or agent tools.
// Each request has an independent private process/server and clean workspace.
type Generator struct {
	Binary, CredentialHome string
	Timeout                time.Duration
	OnSession              func(string) error
	// AuthorizeProfile is supplied only by trusted assigned-task composition.
	// Nil preserves the original two-profile live fixture restriction.
	AuthorizeProfile func(agent.Profile) bool
}

func (g Generator) Generate(ctx context.Context, profile agent.Profile, prompt string) (agent.Generation, error) {
	result := agent.Generation{Stopped: true}
	if !filepath.IsAbs(g.Binary) || !filepath.IsAbs(g.CredentialHome) || g.Timeout <= 0 || g.Timeout > 2*time.Minute || len(prompt) > 64<<10 || strings.TrimSpace(prompt) == "" {
		return result, errors.New("invalid OpenCode generation configuration")
	}
	if !g.permitsProfile(profile) {
		return result, errors.New("unsupported role profile")
	}

	if _, err := RunArgs(profile.Model.ProviderID+"/"+profile.Model.ID, "validate"); err != nil {
		return result, err
	}
	if strings.ContainsAny(profile.Model.Variant, " \t\r\n\x00") {
		return result, errors.New("invalid model variant")
	}
	ctx, cancel := context.WithTimeout(ctx, g.Timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "gao-model-request-")
	if err != nil {
		return result, err
	}
	defer func() {
		if result.Stopped {
			_ = os.RemoveAll(dir)
		}
	}()
	policy := map[string]any{"permissions": []map[string]string{{"action": "*", "resource": "*", "effect": "deny"}}, "policies": []map[string]string{{"action": "tool.use", "resource": "*", "effect": "deny"}, {"action": "mcp.use", "resource": "*", "effect": "deny"}, {"action": "plugin.use", "resource": "*", "effect": "deny"}, {"action": "skill.use", "resource": "*", "effect": "deny"}, {"action": "websearch.use", "resource": "*", "effect": "deny"}}}
	// Runtime invocation is a root process; subagent describes the orchestrator's
	// delegated role, not a fabricated native parent/child session relationship.
	policy["agents"] = map[string]any{profile.ID: map[string]any{"mode": "all", "steps": 2, "model": profile.Model.ProviderID + "/" + profile.Model.ID, "description": "Orchestrator text-only role", "system": "Return only the requested JSON. Never call tools or execute code.", "permissions": []map[string]string{{"action": "*", "resource": "*", "effect": "deny"}}}}
	config, _ := json.Marshal(policy)
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), config, 0600); err != nil {
		return result, err
	}
	// Never inherit DATABASE_URL, GH_TOKEN, Docker settings or arbitrary env.
	env := []string{"HOME=" + g.CredentialHome, "PATH=" + os.Getenv("PATH")}
	version := &generationBuffer{limit: 1024, cancel: cancel}
	stopped, err := supervise(ctx, g.Binary, dir, []string{"--version"}, env, version)
	result.Stopped = stopped
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(version.buf.String()) != "opencode v"+Version {
		return result, errors.New("unsupported OpenCode runtime version")
	}
	model := profile.Model.ProviderID + "/" + profile.Model.ID
	if profile.Model.Variant != "" {
		model += "#" + profile.Model.Variant
	}
	var text strings.Builder
	unexpected := ""
	nativeRetries := 0
	sessionObserved := false
	var sessionErr error
	run, err := runWithAgent(ctx, g.Binary, dir, model, prompt, profile.ID, env, func(event Event) {
		if !sessionObserved {
			sessionObserved = true
			if g.OnSession != nil {
				sessionErr = g.OnSession(event.SessionID)
				if sessionErr != nil {
					cancel()
				}
			}
		}
		switch event.Type {
		case "text":
			text.WriteString(event.Part.Text)
		case "retry":
			nativeRetries++
			if nativeRetries > 1 {
				unexpected = "retry_limit"
				cancel()
			}
		case "step_start", "step_finish", "reasoning", "error":
		default:
			unexpected = "unknown"
			if len(event.Type) < 40 && strings.IndexFunc(event.Type, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r == '_') }) == -1 {
				unexpected = event.Type
			}
			cancel()
		}
		if text.Len() > 32<<10 {
			cancel()
		}
	})
	result.Stopped, result.SessionID = run.Stopped, run.SessionID
	result.NativeRetries = nativeRetries
	if sessionErr != nil {
		return result, errors.Join(err, sessionErr)
	}
	if unexpected != "" {
		return result, errors.Join(err, fmt.Errorf("unexpected event in text-only session: %s", unexpected))
	}
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(text.String()) == "" || text.Len() > 32<<10 {
		return result, errors.New("invalid OpenCode text response")
	}
	for _, event := range run.Events {
		if event.Type == "step_finish" && len(event.Part.Tokens) > 0 && len(event.Part.Tokens) < 4096 && json.Valid(event.Part.Tokens) {
			result.ReportedUsage = append(result.ReportedUsage[:0], event.Part.Tokens...)
		}
	}
	result.Text = text.String()
	return result, nil
}

type generationBuffer struct {
	buf      bytes.Buffer
	limit    int
	cancel   context.CancelFunc
	exceeded bool
}

func (w *generationBuffer) Write(p []byte) (int, error) {
	if w.exceeded || w.buf.Len()+len(p) > w.limit {
		w.exceeded = true
		w.cancel()
		return len(p), nil
	}
	_, err := w.buf.Write(p)
	return len(p), err
}

func (g Generator) GenerateObserved(ctx context.Context, p agent.Profile, prompt string, observer func(string) error) (agent.Generation, error) {
	previous := g.OnSession
	g.OnSession = func(id string) error {
		if observer != nil {
			if err := observer(id); err != nil {
				return err
			}
		}
		if previous != nil {
			return previous(id)
		}
		return nil
	}
	return g.Generate(ctx, p, prompt)
}

func (g Generator) permitsProfile(p agent.Profile) bool {
	if g.AuthorizeProfile != nil {
		return g.AuthorizeProfile(p)
	}
	return p.ID == "codex-primary" && p.Mode == "primary" && p.Priority == 100 && p.Model.ProviderID == "openai" || p.ID == "gemini-assistant" && p.Mode == "subagent" && p.Priority == 50 && p.Model.ProviderID == "google"
}
