//go:build darwin || linux

package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const ownerLabel = "dev.go-agent-orchestrator.runner-owner"

type engineExit int

func (engineExit) Error() string { return "sandbox engine command failed" }

type command func(context.Context, []byte, int, func([]byte), ...string) ([]byte, error)

type Manager struct {
	root, image string
	limits      Limits
	call        command
}

type journal struct {
	JobID       string `json:"job_id"`
	Owner       string `json:"owner"`
	ContainerID string `json:"container_id,omitempty"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var imagePattern = regexp.MustCompile(`^(sha256:[0-9a-f]{64}|[a-z0-9./:_-]+@sha256:[0-9a-f]{64})$`)

// New accepts a trusted, locally available image pinned by content digest.
// The image must provide /bin/sleep, /bin/tar and /bin/chmod and contain no
// credentials. No automatic image pull or host bind mount is permitted.
func New(root, binary, image string, limits Limits) (*Manager, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(binary) || !imagePattern.MatchString(image) || limits.CPUs < 1 || limits.CPUs > 4 || limits.MemoryBytes < 64<<20 || limits.MemoryBytes > 2<<30 || limits.WorkspaceBytes < 1<<20 || limits.WorkspaceBytes > 256<<20 || limits.PIDs < 8 || limits.PIDs > 128 || limits.Timeout <= 0 || limits.Timeout > 10*time.Minute {
		return nil, errors.New("invalid sandbox configuration")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("sandbox journal root must be a private directory")
	}
	m := &Manager{root: root, image: image, limits: limits}
	m.call = func(ctx context.Context, input []byte, limit int, onOutput func([]byte), args ...string) ([]byte, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdin = bytes.NewReader(input)
		cmd.WaitDelay = time.Second
		out := &bounded{limit: limit, cancel: cancel, onOutput: onOutput}
		stderr := &bounded{limit: 64 << 10, cancel: cancel}
		cmd.Stdout = out
		cmd.Stderr = stderr
		err := cmd.Run()
		if out.exceeded || stderr.exceeded {
			return out.Bytes(), ErrOutputLimit
		}
		if err != nil {
			if ctx.Err() != nil {
				return out.Bytes(), ctx.Err()
			}
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return out.Bytes(), engineExit(exit.ExitCode())
			}
			return out.Bytes(), errors.New("sandbox engine command failed")
		}
		return out.Bytes(), nil
	}
	return m, nil
}

type bounded struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
	cancel   context.CancelFunc
	onOutput func([]byte)
}

func (w *bounded) Bytes() []byte { return w.buf.Bytes() }

func (w *bounded) Write(p []byte) (int, error) {
	n := len(p)
	if w.buf.Len()+n > w.limit {
		w.exceeded = true
		w.cancel()
		return n, nil
	}
	w.buf.Write(p)
	if w.onOutput != nil {
		w.onOutput(append([]byte(nil), p...))
	}
	return n, nil
}

func (m *Manager) save(j journal) error {
	dir := filepath.Join(m.root, j.JobID)
	f, err := os.OpenFile(filepath.Join(dir, "state.tmp"), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(j)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(filepath.Join(dir, "state.tmp"), filepath.Join(dir, "state.json")); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (m *Manager) lock(id string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(m.root, id, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrBusy
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}

type inspection struct {
	ID    string
	State struct {
		Running, OOMKilled bool
		Pid                int
	}
	Config struct {
		User    string
		Env     []string
		Labels  map[string]string
		Volumes map[string]json.RawMessage
	}
	HostConfig struct {
		IpcMode, PidMode, UTSMode, CgroupnsMode string
		NetworkMode                             string
		ReadonlyRootfs, Privileged              bool
		CapDrop, CapAdd, SecurityOpt, Binds     []string
		Memory, MemorySwap, NanoCpus, PidsLimit int64
		Tmpfs                                   map[string]string
	}
	Mounts []json.RawMessage
}

func (m *Manager) inspect(ctx context.Context, j journal) (inspection, error) {
	var v inspection
	out, err := m.call(ctx, nil, 1<<20, nil, "container", "inspect", "gao-"+j.JobID)
	if err != nil {
		return v, err
	}
	var values []inspection
	if json.Unmarshal(out, &values) != nil || len(values) != 1 {
		return v, errors.New("invalid sandbox inspection")
	}
	v = values[0]
	if v.ID == "" || v.Config.Labels[ownerLabel] != j.Owner || (j.ContainerID != "" && v.ID != j.ContainerID) {
		return v, errors.New("sandbox ownership mismatch")
	}
	return v, nil
}

func (m *Manager) policy(v inspection) error {
	h := v.HostConfig
	l := m.limits
	if !v.State.Running || v.Config.User != "10001:10001" || h.NetworkMode != "none" || h.IpcMode != "private" || h.PidMode == "host" || h.UTSMode == "host" || h.CgroupnsMode != "private" || !h.ReadonlyRootfs || h.Privileged || len(h.Binds) > 0 || len(h.CapAdd) > 0 || len(v.Mounts) > 0 || len(v.Config.Volumes) > 0 || h.Memory != l.MemoryBytes || h.MemorySwap != l.MemoryBytes || h.NanoCpus != int64(l.CPUs)*1e9 || h.PidsLimit != int64(l.PIDs) || len(h.Tmpfs) != 3 || h.Tmpfs["/workspace"] == "" || h.Tmpfs["/base"] == "" || h.Tmpfs["/tmp"] == "" {
		return errors.New("sandbox isolation policy not enforced")
	}
	workspaceOptions := strings.Split(h.Tmpfs["/workspace"], ",")
	if contains(workspaceOptions, "exec") != l.ExecutableWorkspace || contains(workspaceOptions, "noexec") == l.ExecutableWorkspace {
		return errors.New("workspace execution policy mismatch")
	}
	if !contains(h.CapDrop, "ALL") || !contains(h.SecurityOpt, "no-new-privileges") {
		return errors.New("sandbox privileges not restricted")
	}
	for _, env := range v.Config.Env {
		key, _, _ := strings.Cut(env, "=")
		if key != "PATH" && key != "HOME" && key != "TMPDIR" {
			return errors.New("unexpected sandbox environment")
		}
	}
	return nil
}
func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want || strings.HasPrefix(value, want+"=") {
			return true
		}
	}
	return false
}

func (m *Manager) stop(ctx context.Context, j journal) (bool, error) {
	v, err := m.inspect(ctx, j)
	if err != nil {
		return false, ErrStopUnconfirmed
	}
	if v.State.Running || v.State.Pid != 0 {
		_, _ = m.call(ctx, nil, 64<<10, nil, "kill", "--signal", "KILL", v.ID)
	}
	for {
		v, err = m.inspect(ctx, j)
		if err != nil {
			return false, ErrStopUnconfirmed
		}
		if !v.State.Running && v.State.Pid == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return false, ErrStopUnconfirmed
		case <-time.After(50 * time.Millisecond):
		}
	}
	_, err = m.call(ctx, nil, 64<<10, nil, "rm", v.ID)
	return true, err
}

// Run never re-submits an existing job ID. Exported data is captured as an
// immutable archive, then withheld until the entire container is stopped.
func (m *Manager) Run(ctx context.Context, job Job) (result Result, runErr error) {
	result = Result{JobID: job.ID}
	if !idPattern.MatchString(job.ID) {
		return result, errors.New("invalid sandbox job identity")
	}
	// Reserve identity before any validation/preflight can return a known-stop
	// result. Only the winner of this atomic claim can prove no job was submitted.
	dir := filepath.Join(m.root, job.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		if os.IsExist(err) {
			result.Reason = "RECONCILIATION_REQUIRED"
			return result, ErrAlreadySubmitted
		}
		return result, err
	}
	unlock, err := m.lock(job.ID)
	if err != nil {
		return result, err
	}
	defer unlock()
	result.Stopped = true // this new, exclusively owned attempt has no workload
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return result, err
	}
	j := journal{JobID: job.ID, Owner: hex.EncodeToString(nonce), Status: "RESERVED"}
	if err := m.save(j); err != nil {
		return result, err
	}
	createAttempted := false
	defer func() { m.finalize(ctx, &j, createAttempted, &result, &runErr) }()
	if len(job.Argv) == 0 || len(job.Argv) > 128 || !strings.HasPrefix(job.Argv[0], "/") {
		return result, errors.New("invalid sandbox job")
	}
	total := 0
	for _, arg := range job.Argv {
		total += len(arg)
		if strings.ContainsRune(arg, 0) || total > 128<<10 {
			return result, errors.New("invalid sandbox argv")
		}
	}
	exports := []string{"."}
	if len(job.ExportPaths) > 0 {
		if len(job.ExportPaths) > maxFiles {
			return result, ErrOutputLimit
		}
		exports = nil
		seen := map[string]bool{}
		for _, name := range job.ExportPaths {
			if !safePath(name) || seen[name] {
				return result, errors.New("invalid export path")
			}
			if _, ok := job.Files[name]; !ok {
				return result, errors.New("export must select an input file")
			}
			seen[name] = true
			exports = append(exports, "./"+name)
		}
	}
	base, err := pack(job.Files, true)
	if err != nil {
		return result, err
	}
	workspace, err := pack(job.Files, false)
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, m.limits.Timeout)
	defer cancel()
	security, err := m.call(ctx, nil, 64<<10, nil, "info", "--format", "{{json .SecurityOptions}}")
	if err != nil {
		return result, err
	}
	var options []string
	if json.Unmarshal(security, &options) != nil || !contains(options, "name=seccomp,profile=builtin") {
		return result, errors.New("Docker builtin seccomp policy not confirmed")
	}
	// Refuse image-declared anonymous mounts and inherited credential variables.
	out, err := m.call(ctx, nil, 1<<20, nil, "image", "inspect", m.image)
	if err != nil {
		return result, err
	}
	var images []inspection
	if json.Unmarshal(out, &images) != nil || len(images) != 1 || len(images[0].Config.Volumes) > 0 {
		return result, errors.New("unsupported sandbox image")
	}
	for _, env := range images[0].Config.Env {
		key, _, _ := strings.Cut(env, "=")
		if key != "PATH" {
			return result, errors.New("sandbox image contains unexpected environment")
		}
	}
	j.Status = "PROVISIONING"
	if err := m.save(j); err != nil {
		return result, err
	}
	createAttempted = true
	result.Stopped = false
	l := m.limits
	workspaceMode := "noexec"
	if l.ExecutableWorkspace {
		workspaceMode = "exec"
	}
	args := []string{"create", "--pull=never", "--name", "gao-" + job.ID, "--label", ownerLabel + "=" + j.Owner, "--network", "none", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--ipc", "private", "--cgroupns", "private", "--user", "10001:10001", "--init", "--no-healthcheck", "--log-driver", "none", "--cpus", strconv.Itoa(l.CPUs), "--memory", strconv.FormatInt(l.MemoryBytes, 10), "--memory-swap", strconv.FormatInt(l.MemoryBytes, 10), "--pids-limit", strconv.Itoa(l.PIDs), "--shm-size", "1m", "--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=8m,mode=1777", "--tmpfs", fmt.Sprintf("/workspace:rw,%s,nosuid,nodev,size=%d,uid=10001,gid=10001,mode=0700", workspaceMode, l.WorkspaceBytes), "--tmpfs", fmt.Sprintf("/base:rw,noexec,nosuid,nodev,size=%d,mode=0700", l.WorkspaceBytes), "--env", "PATH=/usr/local/bin:/usr/bin:/bin", "--env", "HOME=/tmp", "--env", "TMPDIR=/tmp", "--workdir", "/workspace", "--entrypoint", "/bin/sleep", m.image, "2147483647"}
	out, err = m.call(ctx, nil, 64<<10, nil, args...)
	if err != nil {
		return result, err
	}
	j.ContainerID = strings.TrimSpace(string(out))
	result.ContainerID = j.ContainerID
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(j.ContainerID) {
		j.ContainerID = ""
		return result, errors.New("invalid sandbox container identity")
	}
	if err := m.save(j); err != nil {
		return result, err
	}
	if _, err := m.call(ctx, nil, 64<<10, nil, "start", j.ContainerID); err != nil {
		return result, err
	}
	v, err := m.inspect(ctx, j)
	if err != nil {
		return result, err
	}
	if err := m.policy(v); err != nil {
		return result, err
	}
	out, err = m.call(ctx, nil, 64<<10, nil, "exec", "--user", "10001:10001", j.ContainerID, "/bin/cat", "/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.swap.max", "/sys/fs/cgroup/pids.max", "/sys/fs/cgroup/cpu.max")
	if err != nil || !m.cgroups(out) {
		return result, errors.New("kernel resource limits not confirmed (cgroup v2 required)")
	}
	if _, err := m.call(ctx, base, 64<<10, nil, "exec", "--user", "0:0", "-i", j.ContainerID, "/bin/tar", "-xf", "-", "-C", "/base"); err != nil {
		return result, err
	}
	if _, err := m.call(ctx, nil, 64<<10, nil, "exec", "--user", "0:0", j.ContainerID, "/bin/chmod", "-R", "a=rX", "/base"); err != nil {
		return result, err
	}
	if _, err := m.call(ctx, workspace, 64<<10, nil, "exec", "--user", "10001:10001", "-i", j.ContainerID, "/bin/tar", "-xf", "-", "-C", "/workspace"); err != nil {
		return result, err
	}
	j.Status = "RUNNING"
	if err := m.save(j); err != nil {
		return result, err
	}
	args = append([]string{"exec", "--user", "10001:10001", "--workdir", "/workspace", j.ContainerID}, job.Argv...)
	result.Stdout, err = m.call(ctx, nil, 1<<20, job.OnOutput, args...)
	if err != nil {
		var exit engineExit
		if errors.As(err, &exit) {
			code := int(exit)
			result.ExitCode = &code
		}
		return result, err
	}
	exportArgs := append([]string{"exec", "--user", "10001:10001", j.ContainerID, "/bin/tar", "-cf", "-", "-C", "/workspace"}, exports...)
	out, err = m.call(ctx, nil, maxArchive, nil, exportArgs...)
	if err != nil {
		return result, err
	}
	result.Files, err = unpack(out)
	return result, err
}

func (m *Manager) finalize(ctx context.Context, j *journal, createAttempted bool, result *Result, runErr *error) {
	j.Status = "REMOVED"
	if createAttempted {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		stopped, err := m.stop(stopCtx, *j)
		result.Stopped = stopped
		if !stopped {
			result.Quarantined = true
			result.Reason = "TERMINATION_UNCONFIRMED"
			j.Status = "QUARANTINED"
			*runErr = errors.Join(*runErr, ErrStopUnconfirmed)
		} else if err != nil {
			result.Reason = "RESOURCE_CLEANUP_PENDING"
			j.Status = "CLEANUP_PENDING"
			*runErr = errors.Join(*runErr, err)
		}
	}
	if result.Reason == "" && *runErr != nil {
		result.Reason = "EXECUTION_FAILED"
		if errors.Is(*runErr, context.Canceled) || errors.Is(*runErr, context.DeadlineExceeded) {
			result.Reason = "INTERRUPTED"
		}
		if errors.Is(*runErr, ErrOutputLimit) {
			result.Reason = "OUTPUT_LIMIT"
		}
	}
	j.Reason = result.Reason
	if err := m.save(*j); err != nil {
		*runErr = errors.Join(*runErr, err)
	}
	if *runErr != nil {
		result.Files = nil
	}
}

// Reconcile never executes a job again. An unavailable engine or mismatched
// resource identity preserves quarantine; an active lifecycle lock is respected.
func (m *Manager) Reconcile(ctx context.Context, id string) (Result, error) {
	result := Result{JobID: id}
	if !idPattern.MatchString(id) {
		return result, errors.New("invalid job identity")
	}
	unlock, err := m.lock(id)
	if err != nil {
		return result, err
	}
	defer unlock()
	j, err := m.readJournal(id)
	if err != nil {
		return result, err
	}
	result.ContainerID = j.ContainerID
	if j.Status == "RESERVED" && j.ContainerID == "" {
		// Creation intent must be durably recorded before any engine submission.
		j.Status = "REMOVED"
		result.Stopped = true
		return result, m.save(j)
	}
	if j.Status == "REMOVED" {
		result.Stopped = true
		result.Reason = j.Reason
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result.Stopped, err = m.stop(ctx, j)
	if !result.Stopped {
		result.Quarantined = true
		result.Reason = "TERMINATION_UNCONFIRMED"
		j.Status = "QUARANTINED"
	} else if err != nil {
		result.Reason = "RESOURCE_CLEANUP_PENDING"
		j.Status = "CLEANUP_PENDING"
	} else {
		j.Status = "REMOVED"
	}
	j.Reason = result.Reason
	return result, errors.Join(err, m.save(j))
}

func (m *Manager) readJournal(id string) (journal, error) {
	f, err := os.Open(filepath.Join(m.root, id, "state.json"))
	if err != nil {
		return journal{}, err
	}
	defer f.Close()
	var j journal
	if json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&j) != nil || j.JobID != id || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(j.Owner) {
		return journal{}, ErrStopUnconfirmed
	}
	return j, nil
}

// RecoverPending reads durable journal identities after startup and only
// reconciles their existing containers. Busy attempts stay with their owner.
func (m *Manager) RecoverPending(ctx context.Context) ([]Result, error) {
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return nil, err
	}
	var results []Result
	var failures []error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return results, errors.Join(append(failures, err)...)
		}
		id := entry.Name()
		if !entry.IsDir() || !idPattern.MatchString(id) {
			continue
		}
		if state, err := m.readJournal(id); err == nil && state.Status == "REMOVED" {
			continue
		}
		result, err := m.Reconcile(ctx, id)
		if errors.Is(err, ErrBusy) {
			continue
		}
		if err != nil {
			if !result.Stopped {
				result.Quarantined = true
			}
			failures = append(failures, err)
		}
		results = append(results, result)
	}
	return results, errors.Join(failures...)
}

func (m *Manager) cgroups(out []byte) bool {
	fields := strings.Fields(string(out))
	if len(fields) != 5 {
		return false
	}
	values := make([]int64, 5)
	for i, field := range fields {
		v, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return false
		}
		values[i] = v
	}
	return values[0] == m.limits.MemoryBytes && values[1] == 0 && values[2] == int64(m.limits.PIDs) && values[4] > 0 && values[3] == int64(m.limits.CPUs)*values[4]
}
