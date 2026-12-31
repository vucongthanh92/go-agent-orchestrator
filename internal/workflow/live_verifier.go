//go:build darwin || linux

package workflow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

// SandboxVerifier never executes model-authored code on the credential host.
type SandboxVerifier struct {
	Manager  *sandbox.Manager
	Observer VerificationObserver
	JobID    string
}
type VerificationObserver interface {
	Submitted(context.Context, string) error
	Stopped(context.Context, string, bool) error
}

const verifierScript = `set -eu
exec 2>&1
export PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin TMPDIR=/workspace/.tmp
export HOME=/workspace GOCACHE=/workspace/.cache GOMAXPROCS=2 GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
mkdir -p "$GOCACHE" "$TMPDIR"
cp -R /opt/gao-cache/. "$GOCACHE/"
set +e
go test -count=1 .
a=$?
go test -race -count=1 .
b=$?
go vet .
c=$?
printf '\nGAO_CHECK_EXIT %s %s %s\n' "$a" "$b" "$c"
exit 0
`

func (v SandboxVerifier) Check(ctx context.Context, label, source string) (LiveCheck, error) {
	check := LiveCheck{}
	if v.Manager == nil {
		return check, errors.New("missing sandbox verifier")
	}
	id := v.JobID
	if id == "" {
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return check, err
		}
		id = "verify-" + hex.EncodeToString(nonce)
	}
	files := map[string][]byte{}
	for name, data := range fixtureFiles(source) {
		files[name] = []byte(data)
	}
	if v.Observer != nil {
		if err := v.Observer.Submitted(ctx, id); err != nil {
			return LiveCheck{Stopped: true}, err
		}
	}
	result, err := v.Manager.Run(ctx, sandbox.Job{ID: id, Files: files, Argv: []string{"/bin/sh", "-c", verifierScript}, ExportPaths: []string{"go.mod", "credit.go", "credit_test.go"}})
	check.Stopped = result.Stopped && !result.Quarantined
	check.OutputDigest = digest(string(result.Stdout))
	if v.Observer != nil {
		if stopErr := v.Observer.Stopped(context.WithoutCancel(ctx), id, check.Stopped); stopErr != nil {
			return check, errors.Join(err, stopErr)
		}
	}
	if err != nil {
		return check, err
	}
	if !check.Stopped || len(result.Files) != len(files) {
		return check, errors.New("unconfirmed verifier snapshot")
	}
	for name, data := range files {
		if string(result.Files[name]) != string(data) {
			return check, fmt.Errorf("frozen snapshot changed: %s", name)
		}
	}
	output := string(result.Stdout)
	check.Passed = strings.HasSuffix(output, "\nGAO_CHECK_EXIT 0 0 0\n")
	check.Regression = !check.Passed && strings.HasSuffix(output, "\nGAO_CHECK_EXIT 1 1 0\n") && strings.Count(output, "duplicate-credit invariant: got 200, want 100") == 2
	return check, nil
}
