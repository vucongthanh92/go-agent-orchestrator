//go:build darwin || linux

package opencode

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Model a child that became visible in the group after the initial signal.
// Teardown must keep terminating it, rather than merely observe until timeout.
func TestStopProofTerminatesSurvivingGroupMember(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", "printf ready > ready; sleep 0.2; printf late > late-write")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	group := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = syscall.Kill(-group, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("fixture process was not reaped")
		}
	})
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture did not become ready")
		}
		time.Sleep(time.Millisecond)
	}
	if err := waitGroupStopped(group); err != nil {
		t.Fatalf("surviving member stop unconfirmed: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "late-write")); !os.IsNotExist(err) {
		t.Fatalf("fixture wrote after teardown: %v", err)
	}
}

func TestOnlyZombies(t *testing.T) {
	for _, tc := range []struct {
		list    string
		stopped bool
	}{
		{"12 Z\n12 Z+\n13 S", true},
		{"12 Z\n12 S", false},
		{"13 Z", false},
		{"12 Z\ninvalid", false},
		{"", false},
	} {
		if got := onlyZombies([]byte(tc.list), 12); got != tc.stopped {
			t.Errorf("process states %q: got %t, want %t", tc.list, got, tc.stopped)
		}
	}
}
