//go:build darwin || linux

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputLimitCannotBeBypassedByIOCopy(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := &bounded{limit: 4, cancel: cancel}
	if _, err := io.Copy(w, io.LimitReader(strings.NewReader("too much output"), 15)); err != nil {
		t.Fatal(err)
	}
	if !w.exceeded || ctx.Err() == nil || len(w.Bytes()) > 4 {
		t.Fatal("stream bypassed output limit")
	}
	seen := ""
	w = &bounded{limit: 4, cancel: cancel, onOutput: func(p []byte) { seen += string(p) }}
	if _, err := io.Copy(w, io.LimitReader(strings.NewReader("OK"), 2)); err != nil || seen != "OK" {
		t.Fatal("output callback bypassed", err)
	}
}

func TestAmbiguousLifecycleQuarantinesAndReconciles(t *testing.T) {
	m, err := New(filepath.Join(t.TempDir(), "journal"), "/bin/false", "sha256:"+strings.Repeat("a", 64), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	owner := ""
	creates, executes := 0, 0
	available := false
	m.call = func(_ context.Context, _ []byte, _ int, _ func([]byte), args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte(`["name=seccomp,profile=builtin"]`), nil
		case "image":
			return []byte(`[{"Config":{"Env":["PATH=/bin"]}}]`), nil
		case "create":
			creates++
			for i, arg := range args {
				if arg == "--label" {
					_, owner, _ = strings.Cut(args[i+1], "=")
				}
			}
			return []byte(strings.Repeat("b", 64)), nil
		case "exec":
			executes++
		case "container":
			if available {
				v := inspection{ID: strings.Repeat("b", 64)}
				v.Config.Labels = map[string]string{ownerLabel: owner}
				data, _ := json.Marshal([]inspection{v})
				return data, nil
			}
		case "rm":
			return nil, nil
		}
		return nil, errors.New("simulated daemon disconnection")
	}
	job := Job{ID: "uncertain", Files: map[string][]byte{"credit.go": []byte("fixture")}, Argv: []string{"/bin/true"}}
	result, err := m.Run(t.Context(), job)
	if !errors.Is(err, ErrStopUnconfirmed) || result.Stopped || !result.Quarantined || result.Files != nil {
		t.Fatalf("ambiguous stop accepted %+v %v", result, err)
	}
	data, err := os.ReadFile(filepath.Join(m.root, job.ID, "state.json"))
	if err != nil || !strings.Contains(string(data), "QUARANTINED") {
		t.Fatal("quarantine not persisted", err)
	}
	available = true
	result, err = m.Reconcile(t.Context(), job.ID)
	if err != nil || !result.Stopped || result.Quarantined {
		t.Fatalf("reconcile failed %+v %v", result, err)
	}
	result, err = m.Run(t.Context(), job)
	if !errors.Is(err, ErrAlreadySubmitted) || result.Stopped {
		t.Fatalf("duplicate submission accepted %+v %v", result, err)
	}
	if creates != 1 || executes != 0 {
		t.Fatalf("ambiguous operation replayed: create=%d exec=%d", creates, executes)
	}
}

func TestLifecycleLockAndKernelLimits(t *testing.T) {
	m, err := New(filepath.Join(t.TempDir(), "journal"), "/bin/false", "sha256:"+strings.Repeat("a", 64), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(m.root, "job"), 0700); err != nil {
		t.Fatal(err)
	}
	unlock, err := m.lock("job")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := m.lock("job"); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent lifecycle accepted", err)
	}
	if !m.cgroups([]byte("268435456\n0\n32\n100000 100000")) {
		t.Fatal("valid kernel limits rejected")
	}
	for _, limits := range []string{"max\n0\n32\n100000 100000", "268435456\n0\nmax\n100000 100000", "268435456\n0\n32\nmax 100000", "268435456\n0\n32\n200000 100000"} {
		if m.cgroups([]byte(limits)) {
			t.Fatal("unbounded kernel limits accepted")
		}
	}
}
