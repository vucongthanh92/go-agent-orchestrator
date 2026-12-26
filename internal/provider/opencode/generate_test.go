//go:build darwin || linux

package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
)

func TestGenerateTextOnlyContract(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"text", `{"type":"text","sessionID":"fixture","part":{"text":"{\"ok\":true}"}}`, true},
		{"empty", `{"type":"text","sessionID":"fixture","part":{"text":""}}`, false},
		{"unexpected tool payload", `{"type":"tool_use","sessionID":"fixture","part":{"text":"ok"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := script(t, `if [ "$1" = --version ]; then printf 'opencode v2.5.1\n'; exit; fi
test "$1" = run && test "$2" = --standalone || exit 2
test -z "${DATABASE_URL:-}" && test -z "${GH_TOKEN:-}" || exit 3
printf '%s\n' '`+tc.body+`'
printf '%s\n' '{"type":"step_finish","sessionID":"fixture","part":{"reason":"stop"}}'`)
			t.Setenv("DATABASE_URL", "synthetic-private")
			t.Setenv("GH_TOKEN", "synthetic-private")
			profile := agent.Profile{ID: "codex-primary", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "openai", ID: "fixture", Variant: "low"}}
			result, err := (Generator{Binary: binary, CredentialHome: t.TempDir(), Timeout: 5 * time.Second}).Generate(t.Context(), profile, "synthetic only")
			if (err == nil) != tc.ok || !result.Stopped {
				t.Fatalf("bad generation contract stopped=%t err=%v", result.Stopped, err)
			}
		})
	}
}

func TestLiveTextGeneration(t *testing.T) {
	binary := os.Getenv("OPENCODE_GENERATE_TEST_BINARY")
	home := os.Getenv("OPENCODE_GENERATE_TEST_HOME")
	if binary == "" || home == "" {
		t.Skip("explicit opt-in for a tiny live generation")
	}
	for _, profile := range []agent.Profile{
		{ID: "codex-primary", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "openai", ID: "gpt-5.6-luna", Variant: "low"}},
		{ID: "gemini-assistant", Mode: "subagent", Priority: 50, Model: agent.Model{ProviderID: "google", ID: "gemini-3.6-flash", Variant: "minimal"}},
	} {
		if model := os.Getenv("OPENCODE_GENERATE_TEST_GEMINI_MODEL"); model != "" && profile.ID == "gemini-assistant" {
			profile.Model.ID = model
		}
		t.Run(profile.ID, func(t *testing.T) {
			result, err := (Generator{Binary: binary, CredentialHome: home, Timeout: 90 * time.Second}).Generate(t.Context(), profile, `Return exactly {"ok":true}. No tools, no code execution.`)
			if err != nil || !result.Stopped {
				t.Fatalf("live text request failed; stopped=%t err=%v", result.Stopped, err)
			}
			if !strings.Contains(result.Text, `"ok"`) {
				t.Fatal("unexpected synthetic response")
			}
		})
	}
}

func TestGenerateCancelledWithoutInference(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "unused")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p := agent.Profile{ID: "codex-primary", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "openai", ID: "fixture"}}
	r, err := (Generator{Binary: binary, CredentialHome: t.TempDir(), Timeout: 5 * time.Second}).Generate(ctx, p, "fixture")
	if !errors.Is(err, context.Canceled) || !r.Stopped {
		t.Fatal("cancelled request executed", err)
	}
}

func TestGenerateBoundsNativeRetryMetadata(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(string(rune('0'+count)), func(t *testing.T) {
			events := strings.Repeat(`{"type":"retry","sessionID":"fixture"}`+"\n", count) + `{"type":"text","sessionID":"fixture","part":{"text":"ok"}}` + "\n" + `{"type":"step_finish","sessionID":"fixture","part":{"reason":"stop"}}`
			binary := script(t, `if [ "$1" = --version ];then printf 'opencode v2.5.1\n';exit;fi
printf '%s\n' '`+events+`'`)
			p := agent.Profile{ID: "codex-primary", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "openai", ID: "fixture"}}
			r, err := (Generator{Binary: binary, CredentialHome: t.TempDir(), Timeout: 5 * time.Second}).Generate(t.Context(), p, "fixture")
			if (err == nil) != (count == 1) || !r.Stopped || r.NativeRetries != count {
				t.Fatalf("retry bound failed %+v %v", r, err)
			}
		})
	}
}

func TestSessionObserverFailureStopsRuntime(t *testing.T) {
	binary := script(t, `if [ "$1" = --version ];then printf 'opencode v2.5.1\n';exit;fi
printf '%s\n' '{"type":"step_start","sessionID":"fixture"}'
sleep 60`)
	sentinel := errors.New("synthetic journal unavailable")
	p := agent.Profile{ID: "codex-primary", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "openai", ID: "fixture"}}
	r, err := (Generator{Binary: binary, CredentialHome: t.TempDir(), Timeout: 5 * time.Second}).GenerateObserved(t.Context(), p, "fixture", func(string) error { return sentinel })
	if !r.Stopped || !errors.Is(err, sentinel) {
		t.Fatalf("observer failure lost stop proof %+v %v", r, err)
	}
}
