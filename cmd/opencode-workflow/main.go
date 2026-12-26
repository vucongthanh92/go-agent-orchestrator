//go:build darwin || linux

// Command opencode-workflow exercises the initial live synthetic role flow.
// Durable local receipts deliberately have no API/DB/publication authority.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agent"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/provider/opencode"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/workflow"
)

type operation struct {
	Profile      agent.Profile `json:"profile"`
	Parent       string        `json:"parent,omitempty"`
	Status       string        `json:"status"`
	SessionID    string        `json:"session_id,omitempty"`
	Output       string        `json:"output,omitempty"`
	OutputDigest string        `json:"output_digest,omitempty"`
	// Unknown usage is intentionally null, never an invented zero.
	Usage *int64 `json:"usage"`
}
type receipt struct {
	VerifierSubmitted bool                 `json:"verifier_submitted,omitempty"`
	Config            string               `json:"config"`
	Bundle            workflow.LiveBundle  `json:"bundle"`
	Operations        map[string]operation `json:"operations"`
	PlanApproval      string               `json:"plan_approval,omitempty"`
	TestsApproval     string               `json:"tests_approval,omitempty"`
	SchemaRetryUsed   bool                 `json:"schema_retry_used,omitempty"`
	Blocked           bool                 `json:"needs_human"`
}

func hash(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func save(path string, r receipt) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".receipt-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func run() error {
	root := flag.String("state-dir", "", "absolute private directory dedicated to ONE synthetic run")
	image := flag.String("image", "", "locally built verifier image, pinned by digest")
	binary := flag.String("opencode", "/opt/homebrew/bin/opencode", "absolute pinned OpenCode2.5.1 binary")
	home := flag.String("credential-home", "", "existing credential HOME; used ONLY by trusted text helper")
	stage := flag.String("stage", "plan", "plan, tests or implement")
	approval := flag.String("approve-digest", "", "owner-approved digest from preceding stage")
	retrySchema := flag.Bool("retry-stopped-tests-output", false, "one correction of a stopped nonempty tests output, preserving old receipt; never recover unknown termination")
	gemini := flag.String("gemini-model", "gemini-3.6-flash", "explicit Gemini model ID; minimal variant, no fallback")
	live := flag.Bool("live", false, "explicitly enable billed Codex/Gemini calls for synthetic fixture")
	flag.Parse()
	if !*live || !filepath.IsAbs(*root) || !filepath.IsAbs(*binary) || !filepath.IsAbs(*home) {
		return errors.New("explicit --live and absolute state/binary/credential paths required")
	}
	if *stage != "plan" && *stage != "tests" && *stage != "implement" {
		return errors.New("invalid stage")
	}
	if err := os.MkdirAll(*root, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(*root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("state directory must be private0700")
	}
	lock, err := os.OpenFile(filepath.Join(*root, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("run already owned")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	docker, err := exec.LookPath("docker")
	if err != nil {
		return err
	}
	limits := sandbox.Limits{ExecutableWorkspace: true, CPUs: 1, MemoryBytes: 1 << 30, WorkspaceBytes: 256 << 20, PIDs: 128, Timeout: 2 * time.Minute}
	manager, err := sandbox.New(filepath.Join(*root, "runners"), docker, *image, limits)
	if err != nil {
		return err
	}
	primary, assistant := workflow.LiveProfiles()
	assistant.Model.ID = *gemini
	config := hash([]any{*image, *binary, opencode.Version, primary, assistant, limits, workflow.LiveProtocolVersion, "frozen-credit-v1"})
	path := filepath.Join(*root, "receipt.json")
	r := receipt{Config: config, Operations: map[string]operation{}}
	if data, err := os.ReadFile(path); err == nil {
		if len(data) > 1<<20 || json.Unmarshal(data, &r) != nil {
			return errors.New("invalid receipt")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if *retrySchema {
		if err := allowSchemaRetry(&r, *stage); err != nil {
			return err
		}
	}
	if r.Config != config || r.Blocked || r.Operations == nil {
		return errors.New("configuration changed or run needs human reconciliation")
	}
	for _, op := range r.Operations {
		if op.Status != "STOPPED" {
			return errors.New("incomplete operation: reconcile manually; never replay")
		}
	}
	if *stage == "plan" && len(r.Operations) > 0 {
		return errors.New("plan already attempted")
	}
	if *stage == "tests" && (*approval == "" || *approval != r.Bundle.PlanDigest || r.Bundle.Tests != nil) {
		return errors.New("matching unconsumed plan approval required")
	}
	if *stage == "implement" && (*approval == "" || *approval != r.Bundle.TestsDigest || r.Bundle.Tests == nil || r.Bundle.Verified) {
		return errors.New("matching unconsumed test approval required")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	w := workflow.LiveFixture{VerifierImage: *image, ConfigDigest: config, Generator: opencode.Generator{Binary: *binary, CredentialHome: *home, Timeout: 90 * time.Second}, Primary: primary, Assistant: assistant, Verify: workflow.SandboxVerifier{Manager: manager}}
	if *retrySchema {
		w.OperationPrefix = "schema-retry-"
	}
	w.Verify = journalVerifier{inner: w.Verify, before: func() error { r.VerifierSubmitted = true; return save(path, r) }}
	w.Reserve = func(ctx context.Context, key string, p agent.Profile) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(r.Operations) >= 6 {
			return errors.New("six-call budget exhausted")
		}
		if _, exists := r.Operations[key]; exists {
			return errors.New("operation exists; no replay")
		}
		parent := ""
		roleKey := strings.TrimPrefix(key, "schema-retry-")
		if roleKey == "test-author" {
			parent = "planner"
		}
		if roleKey == "reviewer" {
			parent = "developer"
		}
		if roleKey == "reviewer-repair" {
			parent = "developer-repair"
		}
		r.Operations[key] = operation{Profile: p, Parent: parent, Status: "STARTED"}
		return save(path, r)
	}
	w.Complete = func(_ context.Context, key string, g agent.Generation, callErr error) error {
		op := r.Operations[key]
		op.SessionID = g.SessionID
		op.Output = g.Text
		op.OutputDigest = hash(g.Text)
		op.Status = "STOPPED"
		if !g.Stopped {
			op.Status = "QUARANTINED"
		}
		r.Operations[key] = op
		if callErr != nil || !g.Stopped {
			r.Blocked = true
		}
		return save(path, r)
	}
	switch *stage {
	case "plan":
		r.Bundle, err = w.Plan(ctx)
	case "tests":
		r.PlanApproval = *approval
		r.Bundle, err = w.Tests(ctx, r.Bundle, *approval)
	case "implement":
		r.TestsApproval = *approval
		r.Bundle, err = w.Implement(ctx, r.Bundle, *approval)
	}
	if err != nil {
		r.Blocked = true
	}
	if saveErr := save(path, r); saveErr != nil {
		return saveErr
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(r.Bundle)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Only successful text generation before any sandbox submission can be retried.
// The prior operation remains immutable; every correction gets a distinct key.
func allowSchemaRetry(r *receipt, stage string) error {
	op, ok := r.Operations["test-author"]
	if stage != "tests" || !r.Blocked || r.VerifierSubmitted || r.SchemaRetryUsed || !ok || op.Status != "STOPPED" || op.SessionID == "" || op.OutputDigest == "" || op.OutputDigest == hash("") || r.Bundle.Tests != nil || len(r.Bundle.Checks) != 0 || r.Bundle.Candidate != "" {
		return errors.New("only one stopped tests-output correction before verification is allowed")
	}
	for _, op := range r.Operations {
		if op.Status != "STOPPED" {
			return errors.New("unconfirmed operation cannot be retried")
		}
	}
	r.SchemaRetryUsed = true
	r.Blocked = false
	return nil
}

type journalVerifier struct {
	inner  workflow.LiveVerifier
	before func() error
}

func (v journalVerifier) Check(ctx context.Context, label, source string) (workflow.LiveCheck, error) {
	if err := v.before(); err != nil {
		return workflow.LiveCheck{Stopped: true}, err
	}
	return v.inner.Check(ctx, label, source)
}
