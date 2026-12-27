//go:build darwin || linux

package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ProcessFixture runs only the explicit offline emulator handshake, in a fresh
// directory with no credentials. It cannot be used to activate a native model.
type ProcessFixture struct{ Binary, Root string }

func (f ProcessFixture) Preflight(ctx context.Context, r Requirement) error {
	if !filepath.IsAbs(f.Binary) || !filepath.IsAbs(f.Root) || r.Version != "fixture-only" {
		return ErrUnavailable
	}
	if err := os.MkdirAll(f.Root, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(f.Root, "check-")
	if err != nil {
		return err
	}
	clean := true
	defer func() {
		if clean {
			_ = os.RemoveAll(dir)
		}
	}()
	out, stopped, err := runNative(ctx, f.Binary, dir, []string{"--offline-fixture-check"}, []string{"PATH=/usr/bin:/bin", "HOME=" + dir}, "", 1024, nil)
	if !stopped {
		clean = false
		return ErrStopUnconfirmed
	}
	if err != nil || strings.TrimSpace(string(out)) != "gao-offline-fixture-v1" {
		return ErrUnavailable
	}
	return nil
}
func (f ProcessFixture) Execute(ctx context.Context, c Command) (Result, error) {
	if err := f.Preflight(ctx, c.Requirement); err != nil {
		return Result{Stopped: !errors.Is(err, ErrStopUnconfirmed)}, err
	}
	if c.Requirement.Runtime != "claude" && c.Requirement.Runtime != "codex" && c.Requirement.Runtime != "gemini" {
		return Result{Stopped: true}, errors.New("unsupported fixture runtime")
	}
	dir, err := os.MkdirTemp(f.Root, "request-")
	if err != nil {
		return Result{Stopped: true}, err
	}
	out, stopped, err := runNative(ctx, f.Binary, dir, []string{"--provider", c.Requirement.Runtime}, []string{"PATH=/usr/bin:/bin", "HOME=" + dir}, c.Stdin, c.MaxOutput, nil)
	if stopped {
		_ = os.RemoveAll(dir)
	}
	return Result{Stdout: out, Stopped: stopped}, err
}
