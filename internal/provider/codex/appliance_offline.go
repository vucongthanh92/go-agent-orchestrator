//go:build darwin || linux

package codex

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

// RunOfflineApplianceDeveloper runs only the pinned synthetic App Server
// harness. It passes no endpoint, credential, repository or arbitrary argv.
func RunOfflineApplianceDeveloper(ctx context.Context, manager *sandbox.Manager, id string) (string, error) {
	files := workflow.LiveDeveloperBaseFiles()
	result, err := manager.Run(ctx, sandbox.Job{ID: id, Files: files, Argv: []string{
		"/usr/bin/env", "GAO_CODEX_NATIVE_PROBE=1", "GAO_APP_SERVER_SCENARIO=good",
		"/opt/gao-probe/native.test", "-test.run", "^TestNativeCodexARM64$/^app-server$", "-test.v", "-test.timeout", "40s",
	}})
	if !result.Stopped || result.Quarantined {
		return "", errors.Join(err, sandbox.ErrStopUnconfirmed)
	}
	if err != nil {
		return "", err
	}
	source := string(result.Files["credit.go"])
	if len(result.Files) != len(files) || string(result.Files["go.mod"]) != string(files["go.mod"]) ||
		source != workflow.FixtureCandidate()["credit.go"] {
		return "", errors.New("offline Codex output outside approved fixture scope")
	}
	return source, nil
}
