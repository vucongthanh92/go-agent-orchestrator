//go:build darwin || linux

package opencode

import (
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"os"
	"path/filepath"
	"testing"
)

func TestPreflightNoSubmission(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "controlled")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n[ \"$1\" = --version ] || exit 9\n[ -z \"$DATABASE_URL\" ] || exit 8\nprintf 'opencode v2.5.1'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "synthetic-not-inherited")
	g := Generator{Binary: binary, CredentialHome: dir}
	if err := g.Preflight(t.Context()); err != nil {
		t.Fatal(err)
	}
	g.Binary = filepath.Join(dir, "missing")
	if !errors.Is(g.Preflight(t.Context()), cli.ErrUnavailable) {
		t.Fatal("missing runtime not classified")
	}
}

func TestAssignedAuthorizationPreservesLegacyRestriction(t *testing.T) {
	custom := agent.Profile{ID: "planning-lead", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "anthropic", ID: "fixture"}}
	if (Generator{}).permitsProfile(custom) {
		t.Fatal("legacy fixture implicitly widened")
	}
	g := Generator{AuthorizeProfile: func(p agent.Profile) bool { return p == custom }}
	if !g.permitsProfile(custom) {
		t.Fatal("explicit assigned profile not accepted")
	}
	forged := custom
	forged.Model.ID = "unapproved"
	if g.permitsProfile(forged) {
		t.Fatal("assigned authorization widened model policy")
	}
}
