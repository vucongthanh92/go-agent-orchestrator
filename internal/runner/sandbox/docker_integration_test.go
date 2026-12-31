//go:build darwin || linux

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDockerIsolationAndCancellation(t *testing.T) {
	image := os.Getenv("SANDBOX_TEST_IMAGE")
	if image == "" {
		t.Skip("requires explicit local digest-pinned BusyBox image and Docker")
	}
	t.Setenv("DATABASE_URL", "synthetic-forbidden-database")
	t.Setenv("GH_TOKEN", "synthetic-forbidden-github")
	binary, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"isolation", "cancel", "timeout", "storage", "symlink", "uncertain", "output"} {
		t.Run(scenario, func(t *testing.T) {
			limits := DefaultLimits()
			limits.Timeout = 30 * time.Second
			if scenario == "timeout" {
				limits.Timeout = 10 * time.Second
			}
			m, err := New(filepath.Join(t.TempDir(), "journal"), binary, image, limits)
			if err != nil {
				t.Fatal(err)
			}
			id := fmt.Sprintf("test-%s-%d-%d", scenario, os.Getpid(), time.Now().UnixNano())
			script := `set -eu
test "$(id -u)" = 10001
test -z "${DATABASE_URL:-}"
test -z "${GH_TOKEN:-}"
test ! -e /var/run/docker.sock
test ! -e /var/lib/postgresql
test "$(cat /base/credit.go)" = fixture
if touch /base/changed; then exit 21; fi
if touch /etc/changed; then exit 22; fi
test -z "$(ip route)"
printf candidate > /workspace/credit.go
printf ISOLATION_OK
`
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var onOutput func([]byte)
			if scenario == "cancel" || scenario == "timeout" {
				script = `(printf ready > /workspace/child-started; sleep 60; printf late > /workspace/late) >/dev/null 2>&1 &
setsid /bin/sh -c 'printf ready > /workspace/session-started; sleep 60; printf escaped > /workspace/escaped' >/dev/null 2>&1 &
while ! test -f /workspace/child-started || ! test -f /workspace/session-started; do sleep 0.01; done
printf STARTED
wait`
				if scenario == "cancel" {
					var output strings.Builder
					onOutput = func(p []byte) {
						output.Write(p)
						if strings.Contains(output.String(), "STARTED") {
							cancel()
						}
					}
				}
			}
			if scenario == "storage" {
				script = `if dd if=/dev/zero of=/workspace/large bs=1048576 count=64; then exit 23; fi
rm -f /workspace/large
printf STORAGE_OK`
			}
			if scenario == "symlink" {
				script = `ln -s /etc/passwd /workspace/escape`
			}
			var blocked atomic.Bool
			if scenario == "uncertain" {
				script = `printf EXECUTED`
				onOutput = func(p []byte) {
					if strings.Contains(string(p), "EXECUTED") {
						blocked.Store(true)
					}
				}
				original := m.call
				m.call = func(ctx context.Context, input []byte, limit int, callback func([]byte), args ...string) ([]byte, error) {
					if blocked.Load() && args[0] == "container" {
						return nil, errors.New("synthetic inspection response loss")
					}
					return original(ctx, input, limit, callback, args...)
				}
			}
			if scenario == "output" {
				script = `/bin/cat /dev/zero`
			}
			job := Job{ID: id, Files: map[string][]byte{"credit.go": []byte("fixture")}, Argv: []string{"/bin/sh", "-c", script}, OnOutput: onOutput}
			result, err := m.Run(ctx, job)
			blocked.Store(false)
			// If an assertion fails, still reconcile the owned workload before leaving.
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
				defer stop()
				if recovered, e := m.Reconcile(cleanup, id); e != nil || !recovered.Stopped {
					t.Errorf("runner cleanup unconfirmed %+v %v", recovered, e)
				}
			}()
			if scenario == "uncertain" {
				if !errors.Is(err, ErrStopUnconfirmed) || result.Stopped || !result.Quarantined || result.Files != nil {
					t.Fatalf("lost inspection falsely accepted %+v %v", result, err)
				}
				out, e := exec.Command(binary, "container", "inspect", "--format", "{{.State.Running}}", result.ContainerID).Output()
				if e != nil || strings.TrimSpace(string(out)) != "true" {
					t.Fatal("uncertain fixture did not retain the live resource", e)
				}
				restarted, e := New(m.root, binary, image, limits)
				if e != nil {
					t.Fatal(e)
				}
				recovered, e := restarted.RecoverPending(t.Context())
				if e != nil || len(recovered) != 1 || !recovered[0].Stopped || recovered[0].Quarantined {
					t.Fatalf("quarantined workload could not reconcile after restart %+v %v", recovered, e)
				}
				return
			}
			if !result.Stopped || result.Quarantined {
				t.Fatalf("stop not confirmed %+v %v", result, err)
			}
			if scenario == "cancel" || scenario == "timeout" {
				want := context.Canceled
				if scenario == "timeout" {
					want = context.DeadlineExceeded
				}
				if !errors.Is(err, want) || result.Files != nil || !strings.Contains(string(result.Stdout), "STARTED") {
					t.Fatalf("cancel accepted output %+v %v", result, err)
				}
			} else if scenario == "symlink" {
				if err == nil || result.Files != nil {
					t.Fatal("candidate link accepted")
				}
			} else if scenario == "output" {
				if !errors.Is(err, ErrOutputLimit) || result.Files != nil {
					t.Fatal("output limit not enforced", err)
				}
			} else if err != nil {
				t.Fatalf("fixture failed %+v %v", result, err)
			}
			if scenario == "isolation" && (string(result.Files["credit.go"]) != "candidate" || !strings.Contains(string(result.Stdout), "ISOLATION_OK")) {
				t.Fatalf("invalid fixture snapshot %+v", result)
			}
			if scenario == "storage" && !strings.Contains(string(result.Stdout), "STORAGE_OK") {
				t.Fatal("storage quota was not exercised")
			}
			out, e := exec.Command(binary, "container", "ls", "-a", "--filter", "name=^/gao-"+id+"$", "--format", "{{.ID}}").Output()
			if e != nil || len(strings.TrimSpace(string(out))) != 0 {
				t.Fatal("owned container remained after confirmed stop", e)
			}
		})
	}
}
