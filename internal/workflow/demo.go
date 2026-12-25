package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const base = `package credit
func Total(ids []string) int { return len(ids) * 100 }
`
const candidate = `package credit
func Total(ids []string) int {
	seen := make(map[string]bool)
	for _, id := range ids { seen[id] = true }
	return len(seen) * 100
}
`
const acceptance = `package credit
import "testing"
func TestDuplicateCredit(t *testing.T) {
	if got := Total([]string{"E1","E1"}); got != 100 {
		t.Fatalf("duplicate-credit invariant: got %d, want 100", got)
	}
	if got := Total([]string{"E1","E2"}); got != 200 {
		t.Fatalf("distinct-credit invariant: got %d, want 200", got)
	}
}
`
const fixtureModule = "module example.com/credit\n\ngo 1.27.5\n"
const fixturePlan = "Deduplicate credit by event ID; allow changes only to credit.go."

type DemoReport struct {
	State      string      `json:"state"`
	Reason     string      `json:"reason,omitempty"`
	Plan       string      `json:"plan"`
	Approval   string      `json:"fixture_approval_digest,omitempty"`
	Base       string      `json:"base_id"`
	Candidate  string      `json:"candidate_id,omitempty"`
	Acceptance string      `json:"acceptance_digest"`
	Checks     []demoCheck `json:"checks"`
	Stopped    bool        `json:"runner_stopped"`
	Repairs    int         `json:"repairs"`
	Review     string      `json:"review,omitempty"`
	Findings   []Finding   `json:"findings,omitempty"`
	DurationMS int64       `json:"duration_ms"`
}

type demoCheck struct {
	ID         string          `json:"id"`
	Outcome    string          `json:"outcome"`
	Exit       int             `json:"exit_code"`
	Acceptance string          `json:"acceptance_digest"`
	Output     string          `json:"output_digest"`
	DurationMS int64           `json:"duration_ms"`
	Commands   []CommandResult `json:"commands"`
}

type CommandResult struct {
	Argv         []string `json:"argv"`
	Exit         int      `json:"exit_code"`
	OutputDigest string   `json:"output_digest"`
}

func fixtureCommands() [][]string {
	return [][]string{{"go", "test", "-count=1", "."}, {"go", "test", "-race", "-count=1", "."}, {"go", "vet", "."}}
}

func acceptanceDigest() string {
	bundle, _ := json.Marshal(map[string]any{"files": map[string]string{"credit_test.go": acceptance, "go.mod": fixtureModule}, "commands": fixtureCommands(), "toolchain": runtime.Version()})
	return digest(string(bundle))
}

type demoRunner interface {
	run(context.Context, string) error
}

type Finding struct {
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Summary  string `json:"summary"`
}
type ReviewResult struct {
	Verdict  string    `json:"verdict"`
	Findings []Finding `json:"findings"`
}

type demoStage uint8

const (
	awaitingApproval demoStage = iota
	checkingBase
	implementing
	verifying
	reviewing
	ready
)

func (stage *demoStage) advance(next demoStage) bool {
	if *stage >= ready || next != *stage+1 {
		return false
	}
	*stage = next
	return true
}

type fixtureRunner struct{ timeout bool }

func (r fixtureRunner) run(ctx context.Context, dir string) error {
	if r.timeout {
		<-ctx.Done()
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "credit.go"), []byte(candidate), 0600)
}

func digest(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func fixtureFiles(source string) map[string]string {
	return map[string]string{"go.mod": fixtureModule, "credit.go": source, "credit_test.go": acceptance}
}

func manifest(files map[string]string) string {
	data, _ := json.Marshal(files) // A map of strings always encodes with sorted keys.
	return digest(string(data))
}

func inspect(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	expected := fixtureFiles("")
	if len(entries) != len(expected) {
		return "", errors.New("unexpected workspace entries")
	}
	for _, entry := range entries {
		name := entry.Name()
		want, allowed := expected[name]
		if !allowed || !entry.Type().IsRegular() {
			return "", fmt.Errorf("unexpected workspace path %q", name)
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		if name != "credit.go" && string(data) != want {
			return "", fmt.Errorf("frozen file changed: %s", name)
		}
		expected[name] = string(data)
	}
	return manifest(expected), nil
}

func check(ctx context.Context, dir, id string) demoCheck {
	start := time.Now()
	result := demoCheck{ID: id, Outcome: "PASS", Exit: 0, Acceptance: acceptanceDigest()}
	home, err := os.MkdirTemp("", "fixture-check-home-")
	if err != nil {
		result.Outcome = "ERROR"
		result.Exit = -1
		return result
	}
	defer os.RemoveAll(home)
	cache := os.Getenv("GOCACHE")
	if cache == "" {
		if root, err := os.UserCacheDir(); err == nil {
			cache = filepath.Join(root, "go-build")
		}
	}
	regression := 0
	var combined strings.Builder
	for _, argv := range fixtureCommands() {
		cmd := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"), argv[1:]...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + home, "GOCACHE=" + cache, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "GOFLAGS=", "GOENV=off"}
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			code = -1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			}
			if argv[1] == "test" && code == 1 && strings.Contains(string(out), "duplicate-credit invariant: got 200, want 100") {
				regression++
			} else {
				result.Outcome = "ERROR"
			}
			result.Exit = code
		}
		result.Commands = append(result.Commands, CommandResult{Argv: argv, Exit: code, OutputDigest: digest(string(out))})
		combined.Write(out)
	}
	if result.Outcome != "ERROR" && regression > 0 {
		result.Outcome = "ERROR"
		if regression == 2 {
			result.Outcome = "EXPECTED_REGRESSION"
		}
	}
	result.Output = digest(combined.String())
	result.DurationMS = time.Since(start).Milliseconds()
	return result
}

func Demo(ctx context.Context, scenario string, approved bool) DemoReport {
	files := fixtureFiles(base)
	approval := ""
	if approved {
		approval = approvalDigest(files)
	}
	return runDemo(ctx, fixtureRunner{timeout: scenario == "timeout"}, approval, func(head string) bool {
		return head == manifest(fixtureFiles(candidate))
	}, scenario == "timeout")
}

func approvalDigest(files map[string]string) string {
	return digest(fixturePlan + "\n" + manifest(files) + "\n" + acceptanceDigest())
}

func runDemo(ctx context.Context, runner demoRunner, approval string, review func(string) bool, timeout bool) (report DemoReport) {
	return runWithRepairs(ctx, runner, approval, func(head string) ReviewResult {
		if review(head) {
			return ReviewResult{Verdict: "PASS"}
		}
		return ReviewResult{Verdict: "BLOCKED"}
	}, timeout, 2)
}

func runWithRepairs(ctx context.Context, runner demoRunner, approval string, review func(string) ReviewResult, timeout bool, maxRepairs int) (report DemoReport) {
	start := time.Now()
	defer func() { report.DurationMS = time.Since(start).Milliseconds() }()
	files := fixtureFiles(base)
	report = DemoReport{State: "NEEDS_HUMAN", Plan: fixturePlan, Base: manifest(files), Acceptance: acceptanceDigest(), Checks: []demoCheck{}}
	stage := awaitingApproval
	advance := func(next demoStage) bool {
		if stage.advance(next) {
			return true
		}
		report.Reason = "INVALID_TRANSITION"
		return false
	}
	if approval != approvalDigest(files) {
		report.Reason = "APPROVAL_REQUIRED"
		return
	}
	report.Approval = approval
	if !advance(checkingBase) {
		return
	}
	dirs := make([]string, 2)
	for i := range dirs {
		dir, err := os.MkdirTemp("", "credit-demo-")
		if err != nil {
			report.Reason = "WORKSPACE_ERROR"
			return
		}
		defer os.RemoveAll(dir)
		dirs[i] = dir
		for name, value := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
				report.Reason = "WORKSPACE_ERROR"
				return
			}
		}
	}
	baseline := check(ctx, dirs[0], "base")
	report.Checks = append(report.Checks, baseline)
	baseAfter, err := inspect(dirs[0])
	if err != nil || baseAfter != report.Base || baseline.Outcome != "EXPECTED_REGRESSION" {
		report.Reason = "BASE_REGRESSION_NOT_PROVEN"
		return
	}
	if !advance(implementing) {
		return
	}
	seen := map[string]bool{}
	previousHead := ""
	for {
		deadline := 5 * time.Second
		if timeout {
			deadline = 0 // Force the demo deadline without a sleep.
		}
		runCtx, cancel := context.WithTimeout(ctx, deadline)
		err = runner.run(runCtx, dirs[1])
		cancel()
		// The fake runner is synchronous. Returning means it has stopped writing.
		report.Stopped = true
		head, inspectErr := inspect(dirs[1])
		if inspectErr != nil {
			report.Reason = "SCOPE_OR_ACCEPTANCE_CHANGED"
			return
		}
		report.Candidate = head
		if err != nil {
			report.Reason = "RUNNER_ERROR"
			if errors.Is(err, context.DeadlineExceeded) && head == report.Base {
				report.Reason = "TIMEOUT"
			}
			return
		}
		if previousHead == head {
			report.Reason = "REPEATED_FAILURE"
			return
		}
		if !advance(verifying) {
			return
		}
		verified := check(ctx, dirs[1], "candidate")
		report.Checks = append(report.Checks, verified)
		headAfter, err := inspect(dirs[1])
		if err != nil || headAfter != head {
			report.Reason = "VERIFICATION_FAILED"
			return
		}
		failure := ""
		if verified.Outcome != "PASS" {
			failure = "check/" + verified.Outcome + "/" + head
			if verified.Outcome == "ERROR" && verified.Exit < 0 {
				report.Reason = "CHECK_INFRASTRUCTURE_FAILED"
				return
			}
		}
		if !advance(reviewing) {
			return
		}
		if failure == "" {
			verdict := review(head)
			afterReview, err := inspect(dirs[1])
			if err != nil || afterReview != head {
				report.Reason = "REVIEW_CHANGED_CANDIDATE"
				return
			}
			report.Review = verdict.Verdict
			report.Findings = verdict.Findings
			for _, finding := range verdict.Findings {
				if finding.Severity == "high" || finding.Severity == "critical" {
					report.Reason = "REVIEW_BLOCKED"
					return
				}
			}
			switch verdict.Verdict {
			case "PASS":
				if len(verdict.Findings) > 0 {
					report.Reason = "REVIEW_BLOCKED"
					return
				}
			case "CHANGES_REQUIRED":
				data, _ := json.Marshal(verdict.Findings)
				failure = "review/" + string(data)
			default:
				report.Review, report.Reason = "BLOCKED", "REVIEW_BLOCKED"
				return
			}
		}
		if failure != "" {
			if seen[failure] {
				report.Reason = "REPEATED_FAILURE"
				return
			}
			seen[failure] = true
			if ctx.Err() != nil {
				report.Reason = "TIMEOUT"
				return
			}
			if report.Repairs >= maxRepairs {
				report.Reason = "REPAIR_LIMIT"
				return
			}
			report.Repairs++
			previousHead = head
			stage = implementing
			continue
		}
		if !advance(ready) {
			return
		}
		report.Review, report.State = "PASS", "READY_FOR_PR"
		return
	}
}
