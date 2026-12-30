//go:build darwin || linux

package goverify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

type Status string

const (
	Passed            Status = "passed"
	TestFailed        Status = "test_failed"
	BuildFailed       Status = "build_failed"
	MissingDependency Status = "missing_dependency"
	TimedOut          Status = "timeout"
	CheckFailed       Status = "check_failed"
)

type Check struct {
	JobID        string
	Status       Status
	OutputDigest string
	Stopped      bool
}

type Verifier struct {
	JournalDir   string
	DockerBinary string
}

// The Go and compiler environment is isolated inside RunnerManager. Arguments
// from the validated profile are passed as argv; the shell only sets up paths.
const script = `set -eu
exec 2>&1
export PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin
export HOME=/workspace/.gao-verifier GOCACHE=/workspace/.gao-verifier/build GOMODCACHE=/workspace/.gao-verifier/modules TMPDIR=/workspace/.gao-verifier/tmp
export GOENV=off GOWORK=off GOTOOLCHAIN=local GOSUMDB=off GONOPROXY=none GOFLAGS=-mod=readonly GOMAXPROCS=2 GOPROXY=file:///base/.gao-verifier/proxy
mkdir -p "$TMPDIR" "$GOCACHE"
if [ -d /opt/gao-cache ]; then cp -R /opt/gao-cache/. "$GOCACHE/"; fi
[ "$(go env GOVERSION)" = "go$1" ] || exit 120
cd "/workspace/$2"
shift 2
exec go "$@"
`

func (v Verifier) Run(ctx context.Context, profile execution.Profile, workspace checkout.Workspace, prepared Prepared) ([]Check, error) {
	valid, err := execution.New(profile.RepositoryID, profile.TargetBranch, profile.Settings)
	if err != nil || valid.SchemaVersion != profile.SchemaVersion || profile.VerifierImage == "" ||
		!workspace.VerifyDigest() || workspace.RepositoryID != profile.RepositoryID ||
		prepared.workspaceDigest != workspace.Digest || prepared.profileDigest != hashProfile(profile) {
		return nil, ErrManifest
	}
	digest, err := filesDigest(prepared.files)
	if err != nil || digest != prepared.Digest {
		return nil, ErrDependency
	}
	files := make(map[string][]byte, len(workspace.Files)+len(prepared.files)+1)
	for name, data := range workspace.Files {
		if name == reserved || strings.HasPrefix(name, reserved+"/") {
			return nil, ErrManifest
		}
		files[name] = data
	}
	manifest := reserved + "/prepared"
	files[manifest] = []byte(prepared.Digest)
	for name, data := range prepared.files {
		files[reserved+"/proxy/"+name] = data
	}
	manager, err := sandbox.New(v.JournalDir, v.DockerBinary, profile.VerifierImage, sandbox.Limits{
		CPUs: 2, MemoryBytes: int64(profile.Limits.MemoryMB) << 20, WorkspaceBytes: 256 << 20,
		PIDs: profile.Limits.Processes, Timeout: time.Duration(profile.Limits.CheckTimeoutSeconds) * time.Second, ExecutableWorkspace: true,
	})
	if err != nil {
		return nil, err
	}
	checks := make([]Check, 0, len(profile.Checks))
	for _, argv := range profile.Checks {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return checks, err
		}
		jobID := "go-check-" + hex.EncodeToString(nonce[:])
		args := []string{"/bin/sh", "-c", script, "gao-go-verifier", profile.GoVersion, profile.ModuleDir, argv[1]}
		if argv[1] == "test" {
			args = append(args, "-json")
		}
		args = append(args, argv[2:]...)
		result, runErr := manager.Run(ctx, sandbox.Job{ID: jobID, Files: files, Argv: args, ExportPaths: []string{manifest}})
		sum := sha256.Sum256(result.Stdout)
		check := Check{JobID: jobID, Stopped: result.Stopped && !result.Quarantined, OutputDigest: hex.EncodeToString(sum[:])}
		switch {
		case !check.Stopped:
			checks = append(checks, check)
			return checks, errors.Join(runErr, sandbox.ErrStopUnconfirmed)
		case errors.Is(runErr, context.DeadlineExceeded):
			check.Status = TimedOut
		case runErr == nil && bytes.Equal(result.Files[manifest], files[manifest]):
			check.Status = Passed
		case result.ExitCode != nil && *result.ExitCode == 120:
			checks = append(checks, check)
			return checks, ErrManifest
		case result.ExitCode != nil && *result.ExitCode == 1:
			check.Status = classify(argv[1], result.Stdout)
		default:
			return append(checks, check), errors.Join(runErr, errors.New("Go verifier could not confirm a check result"))
		}
		checks = append(checks, check)
		if check.Status != Passed {
			return checks, nil
		}
	}
	return checks, nil
}

func classify(command string, output []byte) Status {
	text := string(output)
	if strings.Contains(text, "missing go.sum entry") ||
		strings.Contains(text, "module lookup disabled") ||
		strings.Contains(text, "/.gao-verifier/proxy/") && strings.Contains(text, "no such file") {
		return MissingDependency
	}
	if command == "test" {
		for line := range bytes.Lines(output) {
			var event struct{ Action, Test string }
			if json.Unmarshal(line, &event) == nil && event.Action == "fail" && event.Test != "" {
				return TestFailed
			}
		}
		return BuildFailed
	}
	if command == "build" {
		return BuildFailed
	}
	return CheckFailed
}
