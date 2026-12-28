//go:build darwin || linux

package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var ErrStopUnconfirmed = errors.New("OpenCode process group stop unconfirmed")

// Event is the subset of the OpenCode 2.5.1 JSON event stream used by the adapter.
type Event struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Part      struct {
		Text   string          `json:"text"`
		Reason string          `json:"reason"`
		Cost   *float64        `json:"cost"`
		Tokens json.RawMessage `json:"tokens"`
	} `json:"part"`
	Error struct {
		Type string `json:"type"`
	} `json:"error"`
}

type Result struct {
	Events    []Event
	SessionID string
	Stopped   bool
}

// Run supervises one standalone OpenCode command in a caller-provisioned
// workspace. env is explicit. The caller must provide filesystem and network
// isolation, and quarantine the workspace on ErrStopUnconfirmed.
// onEvent, if set, must return promptly and may cancel ctx.
func Run(ctx context.Context, binary, workspace, model, prompt string, env []string, onEvent func(Event)) (Result, error) {
	return runWithAgent(ctx, binary, workspace, model, prompt, "", env, onEvent)
}

func runWithAgent(ctx context.Context, binary, workspace, model, prompt, agentID string, env []string, onEvent func(Event)) (Result, error) {
	if !filepath.IsAbs(binary) || !filepath.IsAbs(workspace) {
		return Result{}, errors.New("OpenCode binary and workspace must be absolute paths")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// Even a caller without a deadline gets a finite standalone run.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	args, err := RunArgs(model, prompt)
	if err != nil {
		return Result{}, err
	}
	if agentID != "" {
		args = append(args[:len(args)-2], "--agent", agentID, "--", prompt)
	}
	stream := eventStream{onEvent: onEvent}
	stopped, runErr := supervise(ctx, binary, workspace, args, env, &stream)
	result := stream.result
	result.Stopped = stopped
	if ctx.Err() != nil || runErr != nil {
		return result, errors.Join(ctx.Err(), runErr, stream.err)
	}
	if stream.err != nil {
		return result, stream.err
	}
	if len(stream.pending) != 0 {
		return result, errors.New("OpenCode returned an incomplete JSON line")
	}
	if !stream.finished {
		return result, errors.New("OpenCode returned no successful terminal step")
	}
	return result, nil
}

func supervise(ctx context.Context, binary, workspace string, args, env []string, stdout io.Writer) (bool, error) {
	if err := ctx.Err(); err != nil {
		return true, err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir = workspace
	cmd.Env = append([]string{}, env...)
	cmd.Stdout = stdout
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return true, fmt.Errorf("start OpenCode: %w", err)
	}
	group := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var runErr error
	select {
	case runErr = <-done:
		runErr = errors.Join(runErr, stopGroup(group))
	case <-ctx.Done():
		killErr := signalGroup(group, syscall.SIGKILL)
		select {
		case <-done:
			stopErr := waitGroupStopped(group)
			runErr = ctx.Err()
			if stopErr != nil {
				runErr = errors.Join(runErr, killErr, stopErr)
			}
		case <-time.After(3 * time.Second):
			return false, errors.Join(ctx.Err(), killErr, ErrStopUnconfirmed)
		}
	}

	return !errors.Is(runErr, ErrStopUnconfirmed), errors.Join(ctx.Err(), runErr)
}

func signalGroup(group int, sig syscall.Signal) error {
	err := syscall.Kill(-group, sig)
	if err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("%w: %v", ErrStopUnconfirmed, err)
	}
	return nil
}

func stopGroup(group int) error {
	signalErr := signalGroup(group, syscall.SIGKILL)
	stopErr := waitGroupStopped(group)
	if stopErr == nil {
		return nil
	}
	return errors.Join(signalErr, stopErr)
}

func waitGroupStopped(group int) error {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			return nil
		}
		// A child may finish forking while the initial group signal is being
		// delivered. Keep terminating the owned group within the same deadline;
		// observation alone can leave that child running after its parent dies.
		if err := signalGroup(group, syscall.SIGKILL); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Some init implementations defer reaping orphaned grandchildren. A zombie
	// cannot execute or write, but kill(0) still reports its process group. Only
	// accept an independently inspected group consisting entirely of zombies;
	// permission errors or an incomplete process listing remain unconfirmed.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/ps", "-axo", "pgid=,stat=").Output()
	if err == nil && onlyZombies(out, group) {
		return nil
	}
	// The last member may have exited while ps took its snapshot.
	if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
		return nil
	}
	return ErrStopUnconfirmed
}

func onlyZombies(list []byte, group int) bool {
	found := false
	for _, line := range strings.Split(strings.TrimSpace(string(list)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return false
		}
		id, err := strconv.Atoi(fields[0])
		if err != nil {
			return false
		}
		if id == group {
			found = true
			if !strings.HasPrefix(fields[1], "Z") {
				return false
			}
		}
	}
	return found
}

const maxStreamBytes = 1 << 20

type eventStream struct {
	pending  []byte
	total    int
	result   Result
	onEvent  func(Event)
	err      error
	finished bool
}

func (s *eventStream) Write(p []byte) (int, error) {
	if s.err != nil {
		return len(p), nil
	}
	s.total += len(p)
	if s.total > maxStreamBytes {
		s.err = errors.New("OpenCode output limit exceeded")
		return len(p), nil
	}
	s.pending = append(s.pending, p...)
	for {
		line, rest, ok := bytes.Cut(s.pending, []byte{'\n'})
		if !ok {
			break
		}
		s.pending = rest
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event Event
		if err := json.Unmarshal(line, &event); err != nil || event.Type == "" || event.SessionID == "" {
			s.err = errors.New("invalid OpenCode JSON event")
			break
		}
		if s.result.SessionID != "" && s.result.SessionID != event.SessionID {
			s.err = errors.New("OpenCode returned events from multiple sessions")
			break
		}
		s.result.SessionID = event.SessionID
		s.result.Events = append(s.result.Events, event)
		switch event.Type {
		case "error":
			s.err = fmt.Errorf("OpenCode provider error: %s", event.Error.Type)
		case "step_start":
			s.finished = false
		case "step_finish":
			s.finished = strings.EqualFold(event.Part.Reason, "stop")
		}
		if s.onEvent != nil {
			s.onEvent(event)
		}
		if s.err != nil {
			break
		}
	}
	return len(p), nil
}
