//go:build darwin || linux

package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const started = `{"type":"step_start","sessionID":"synthetic"}`
const finished = `{"type":"step_finish","sessionID":"synthetic","part":{"reason":"stop"}}`
const response = `{"type":"text","sessionID":"synthetic","part":{"text":"SMOKE_OK"}}`

func TestRunJSON(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		ok           bool
	}{
		{"success", started + "\n" + response + "\n" + finished, true},
		{"provider error", started + "\n" + `{"type":"error","sessionID":"synthetic","error":{"type":"provider.invalid-request"}}`, false},
		{"malformed output", "invalid", false},
		{"unfinished step", started + "\n" + response, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := script(t, "printf '%s\\n' '"+tc.output+"'")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := Run(ctx, binary, t.TempDir(), "example/model", "fixture", nil, nil)
			if (err == nil) != tc.ok || !result.Stopped {
				t.Fatalf("unexpected result %+v, error %v", result, err)
			}
			if tc.ok && (result.SessionID != "synthetic" || len(result.Events) != 3 ||
				result.Events[1].Part.Text != "SMOKE_OK") {
				t.Fatalf("unexpected events: %+v", result)
			}
		})
	}
}

func TestRunCancelsProcessGroup(t *testing.T) {
	binary := script(t, "(sleep 2; printf late > late-write) &\nprintf '%s\\n' '"+started+"'\nwait")
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, err := Run(ctx, binary, dir, "example/model", "fixture", []string{"PATH=/bin:/usr/bin"}, func(event Event) {
		if event.Type == "step_start" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || !result.Stopped || result.SessionID != "synthetic" {
		t.Fatalf("unexpected cancellation result %+v, error %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "late-write")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected late write: %v", err)
	}
}

func script(t *testing.T, body string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return binary
}

func TestLiveCancellation(t *testing.T) {
	binary, model := os.Getenv("OPENCODE_TEST_BINARY"), os.Getenv("OPENCODE_TEST_MODEL")
	if binary == "" || model == "" {
		t.Skip("requires explicit OpenCode binary and model for a live request")
	}
	dir := t.TempDir()
	config := `{"permissions":[{"action":"*","resource":"*","effect":"deny"}]}`
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var cancellationRequested bool
	result, err := Run(ctx, binary, dir, model, "Return only SMOKE_OK. Do not use any tools.",
		[]string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH")}, func(event Event) {
			if event.Type == "step_start" && ctx.Err() == nil {
				cancellationRequested = true
				cancel()
			}
		})
	if !cancellationRequested || !errors.Is(err, context.Canceled) || !result.Stopped || result.SessionID == "" {
		t.Fatalf("live cancellation was not confirmed: stopped=%t, session_seen=%t, err=%v", result.Stopped, result.SessionID != "", err)
	}
}
