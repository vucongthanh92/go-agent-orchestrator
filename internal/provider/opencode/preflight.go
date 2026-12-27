//go:build darwin || linux

package opencode

import (
	"context"
	"errors"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/cli"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Preflight checks only the local binary, never submitting a model request.
func (g Generator) Preflight(ctx context.Context) error {
	if !filepath.IsAbs(g.Binary) || !filepath.IsAbs(g.CredentialHome) {
		return errors.New("invalid OpenCode paths")
	}
	if _, err := os.Stat(g.Binary); err != nil {
		return cli.ErrUnavailable
	}
	dir, err := os.MkdirTemp("", "gao-opencode-check-")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := &generationBuffer{limit: 4096, cancel: cancel}
	stopped, err := supervise(ctx, g.Binary, dir, []string{"--version"}, []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}, out)
	if stopped {
		_ = os.RemoveAll(dir)
	} else {
		return cli.ErrStopUnconfirmed
	}
	if err != nil {
		return err
	}
	if strings.TrimSpace(out.buf.String()) != "opencode v"+Version {
		return errors.New("unsupported OpenCode runtime version")
	}
	return nil
}
