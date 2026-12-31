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
	restarted, err := New(m.root, "/bin/false", m.image, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	restarted.call = m.call
	pending, err := restarted.RecoverPending(t.Context())
	if !errors.Is(err, ErrStopUnconfirmed) || len(pending) != 1 || !pending[0].Quarantined || pending[0].Stopped {
		t.Fatalf("restart falsely confirmed stop: %+v %v", pending, err)
	}
	available = true
	pending, err = restarted.RecoverPending(t.Context())
	if err != nil || len(pending) != 1 || !pending[0].Stopped || pending[0].Quarantined {
		t.Fatalf("restart reconciliation failed: %+v %v", pending, err)
	}
	if pending, err := restarted.RecoverPending(t.Context()); err != nil || len(pending) != 0 {
		t.Fatalf("terminal journal revisited: %+v %v", pending, err)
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

func TestExistingJobCannotClaimStoppedDuringPreflightFailure(t *testing.T) {
	for _, scenario := range []string{"cancelled context", "invalid argv", "unsafe input", "engine unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			m, err := New(filepath.Join(t.TempDir(), "journal"), "/bin/false", "sha256:"+strings.Repeat("a", 64), DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			const id = "existing-live-job"
			if err := os.Mkdir(filepath.Join(m.root, id), 0700); err != nil {
				t.Fatal(err)
			}
			j := journal{JobID: id, Owner: strings.Repeat("c", 32), ContainerID: strings.Repeat("b", 64), Status: "RUNNING"}
			if err := m.save(j); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(m.root, id, "state.json")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			m.call = func(context.Context, []byte, int, func([]byte), ...string) ([]byte, error) {
				calls++
				return nil, errors.New("engine unavailable")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			job := Job{ID: id, Argv: []string{"/bin/true"}}
			switch scenario {
			case "cancelled context":
				cancel()
			case "invalid argv":
				job.Argv = nil
			case "unsafe input":
				job.Files = map[string][]byte{"../escape": []byte("fixture")}
			}
			result, err := m.Run(ctx, job)
			if !errors.Is(err, ErrAlreadySubmitted) || result.Stopped || result.Files != nil || calls != 0 {
				t.Fatalf("existing workload falsely reconciled: stopped=%t calls=%d err=%v", result.Stopped, calls, err)
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(before) {
				t.Fatal("existing lifecycle journal was modified", err)
			}
		})
	}
}

func TestRecoveryDistinguishesReservationFromCreationIntent(t *testing.T) {
	for _, status := range []string{"RESERVED", "PROVISIONING"} {
		t.Run(status, func(t *testing.T) {
			m, err := New(filepath.Join(t.TempDir(), "journal"), "/bin/false", "sha256:"+strings.Repeat("a", 64), DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			const id = "crashed-attempt"
			if err := os.Mkdir(filepath.Join(m.root, id), 0700); err != nil {
				t.Fatal(err)
			}
			if err := m.save(journal{JobID: id, Owner: strings.Repeat("c", 32), Status: status}); err != nil {
				t.Fatal(err)
			}
			calls := 0
			m.call = func(context.Context, []byte, int, func([]byte), ...string) ([]byte, error) {
				calls++
				return nil, errors.New("offline engine")
			}
			result, err := m.Reconcile(t.Context(), id)
			if status == "RESERVED" {
				if err != nil || !result.Stopped || result.Quarantined || calls != 0 {
					t.Fatalf("unsubmitted reservation not recovered %+v calls=%d err=%v", result, calls, err)
				}
			} else if !errors.Is(err, ErrStopUnconfirmed) || result.Stopped || !result.Quarantined || calls != 1 {
				t.Fatalf("ambiguous creation falsely confirmed %+v calls=%d err=%v", result, calls, err)
			}
		})
	}
}

func TestExportSelectionRejectsUnsafePathsBeforeEngine(t *testing.T) {
	for _, paths := range [][]string{{"../escape"}, {"/etc/passwd"}, {"credit.go", "credit.go"}, {"missing"}, {".git/config"}} {
		m, err := New(filepath.Join(t.TempDir(), "journal"), "/bin/false", "sha256:"+strings.Repeat("a", 64), DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		m.call = func(context.Context, []byte, int, func([]byte), ...string) ([]byte, error) { calls++; return nil, nil }
		r, err := m.Run(t.Context(), Job{ID: "export", Files: map[string][]byte{"credit.go": []byte("fixture")}, Argv: []string{"/bin/true"}, ExportPaths: paths})
		if err == nil || !r.Stopped || calls != 0 {
			t.Fatalf("unsafe export reached engine: %v %+v calls=%d", err, r, calls)
		}
	}
}
