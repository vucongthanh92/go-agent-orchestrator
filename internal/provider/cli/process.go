//go:build darwin || linux

package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type nativeBuffer struct {
	buf      bytes.Buffer
	limit    int
	cancel   context.CancelFunc
	exceeded bool
}

func (b *nativeBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		b.exceeded = true
		b.cancel()
		return len(p), nil
	}
	return b.buf.Write(p)
}
func runNative(ctx context.Context, binary, dir string, args, env []string, input string, limit int, started func(int) error) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, true, err
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	stdout := &nativeBuffer{limit: limit, cancel: cancel}
	stderr := &nativeBuffer{limit: 64 << 10, cancel: cancel}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, true, err
	}
	if err = cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, true, errors.New("native CLI start failed")
	}
	group := cmd.Process.Pid
	if started != nil {
		err = started(group)
	}
	if err != nil {
		cancel()
	}
	wrote := make(chan struct{})
	go func() {
		if err == nil {
			_, _ = io.Copy(stdin, strings.NewReader(input))
		}
		_ = stdin.Close()
		close(wrote)
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		_ = syscall.Kill(-group, syscall.SIGKILL)
		select {
		case waitErr = <-done:
		case <-time.After(3 * time.Second):
			return nil, false, ErrStopUnconfirmed
		}
	}
	_ = syscall.Kill(-group, syscall.SIGKILL)
	stopped := nativeGroupStopped(group)
	<-wrote
	if !stopped {
		return nil, false, errors.Join(ErrStopUnconfirmed, err)
	}
	if err != nil {
		return nil, true, err
	}
	if ctx.Err() != nil {
		return nil, true, ctx.Err()
	}
	if stdout.exceeded || stderr.exceeded {
		return nil, true, errors.New("native CLI output limit exceeded")
	}
	if waitErr != nil {
		return nil, true, errors.New("native CLI failed; output withheld")
	}
	return append([]byte(nil), stdout.buf.Bytes()...), true, nil
}
func nativeGroupStopped(group int) bool {
	end := time.Now().Add(time.Second)
	for time.Now().Before(end) {
		if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/ps", "-axo", "pgid=,stat=").Output()
	if err != nil {
		return false
	}
	found := false
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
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
	return found || errors.Is(syscall.Kill(-group, 0), syscall.ESRCH)
}
