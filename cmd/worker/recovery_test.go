package main

import (
	"strings"
	"testing"
)

func TestRecoveryRequiresOptInAndDedicatedSocket(t *testing.T) {
	t.Setenv("GAO_APPLIANCE_RUNNER_OPT_IN", "")
	t.Setenv("DOCKER_HOST", runnerSocket)
	if err := runRecovery(t.Context(), t.TempDir(), "", true); err == nil || !strings.Contains(err.Error(), "explicit") {
		t.Fatalf("expected opt-in rejection, got %v", err)
	}
	t.Setenv("GAO_APPLIANCE_RUNNER_OPT_IN", "true")
	t.Setenv("DOCKER_HOST", "tcp://127.0.0.1:2375")
	if err := runRecovery(t.Context(), t.TempDir(), "", true); err == nil || !strings.Contains(err.Error(), "dedicated") {
		t.Fatalf("expected TCP engine rejection, got %v", err)
	}
	t.Setenv("DOCKER_HOST", runnerSocket)
	t.Setenv("DOCKER_CONTEXT", "some-context")
	if err := runRecovery(t.Context(), t.TempDir(), "", true); err == nil || !strings.Contains(err.Error(), "dedicated") {
		t.Fatalf("expected engine context rejection, got %v", err)
	}
}
