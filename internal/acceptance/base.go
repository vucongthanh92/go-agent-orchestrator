//go:build darwin || linux

// Package acceptance binds the approved plan and frozen tests to a real base.
package acceptance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

var ErrProposal = errors.New("invalid plan or acceptance bundle")
var ErrBaseline = errors.New("existing checks did not pass on the base")
var ErrRegression = errors.New("approved regression was not demonstrated on the base")

type Plan struct {
	Summary     string
	TestPaths   []string
	ChangePaths []string `json:"change_paths,omitempty"`
	Regression  goverify.Regression
}

type Binding struct {
	ProjectID, RunID, BaseSHA, WorkspaceDigest, PolicyDigest string
}

type Frozen struct {
	binding       Binding
	probe         goverify.Regression
	files         map[string][]byte
	changePaths   []string
	profileDigest string
	planDigest    string
	bundleDigest  string
}

func (f Frozen) PlanDigest() string   { return f.planDigest }
func (f Frozen) BundleDigest() string { return f.bundleDigest }

func FreezePlan(binding Binding, profile execution.Profile, workspace checkout.Workspace, plan Plan) (string, error) {
	valid, err := execution.New(profile.RepositoryID, profile.TargetBranch, profile.Settings)
	if err != nil || valid.SchemaVersion != profile.SchemaVersion || binding.ProjectID == "" || binding.RunID == "" || !isDigest(binding.PolicyDigest, 32) ||
		!isDigest(binding.BaseSHA, 20) || binding.BaseSHA != workspace.CommitSHA || binding.WorkspaceDigest != workspace.Digest ||
		!workspace.VerifyDigest() || workspace.RepositoryID != profile.RepositoryID ||
		strings.TrimSpace(plan.Summary) == "" || len(plan.Summary) > 4096 || !plan.Regression.Valid() || len(plan.TestPaths) == 0 || len(plan.TestPaths) > 16 {
		return "", ErrProposal
	}
	paths := slices.Clone(plan.TestPaths)
	slices.Sort(paths)
	target := path.Join(profile.ModuleDir, plan.Regression.Package, plan.Regression.File)
	if !slices.Contains(paths, target) {
		return "", ErrProposal
	}
	for i, name := range paths {
		_, exists := workspace.Files[name]
		if exists || slices.Contains(workspace.OmittedLinks, name) || !sandbox.SafePath(name) || execution.Protected(name) || !strings.HasSuffix(name, "_test.go") ||
			path.Dir(name) != path.Dir(target) || (i > 0 && name == paths[i-1]) {
			return "", ErrProposal
		}
	}
	changes := slices.Clone(plan.ChangePaths)
	slices.Sort(changes)
	if len(changes) > 50 {
		return "", ErrProposal
	}
	for i, name := range changes {
		if name == "." || !candidatePath(profile, name) || (i > 0 && changes[i-1] == name) {
			return "", ErrProposal
		}
	}
	plan.ChangePaths = changes
	plan.TestPaths = paths
	return digest([]any{binding, profile, plan}), nil
}

func Freeze(binding Binding, profile execution.Profile, workspace checkout.Workspace, plan Plan, files map[string][]byte) (Frozen, error) {
	planDigest, err := FreezePlan(binding, profile, workspace, plan)
	if err != nil || len(files) != len(plan.TestPaths) {
		return Frozen{}, ErrProposal
	}
	frozen := make(map[string][]byte, len(files))
	total := 0
	for _, name := range plan.TestPaths {
		body := files[name]
		total += len(body)
		if len(body) == 0 || total > 128<<10 {
			return Frozen{}, ErrProposal
		}
		frozen[name] = slices.Clone(body)
	}
	return Frozen{binding: binding, probe: plan.Regression, files: frozen, changePaths: slices.Clone(plan.ChangePaths), profileDigest: digest(profile), planDigest: planDigest, bundleDigest: digest([]any{planDigest, frozen})}, nil
}

type ApprovalStore interface {
	CheckBaseApprovals(ctx context.Context, project, run, baseSHA, policyDigest, profileDigest, planDigest, bundleDigest string) error
}

type Evidence struct {
	BaseSHA, WorkspaceDigest, PolicyDigest, PlanDigest, BundleDigest, DependencyDigest string
	Baseline                                                                           []goverify.Check
	Regression                                                                         []goverify.Check
	Proven                                                                             bool
	seal                                                                               string
}

type Service struct {
	Approvals ApprovalStore
	Preparer  goverify.Preparer
	Verifier  goverify.Verifier
}

func (s Service) ProveBase(ctx context.Context, frozen Frozen, profile execution.Profile, workspace checkout.Workspace) (Evidence, error) {
	b := frozen.binding
	if s.Approvals == nil || frozen.planDigest == "" || frozen.profileDigest != digest(profile) || b.BaseSHA != workspace.CommitSHA || b.WorkspaceDigest != workspace.Digest ||
		frozen.bundleDigest != digest([]any{frozen.planDigest, frozen.files}) || !workspace.VerifyDigest() {
		return Evidence{}, ErrProposal
	}
	checkApproval := func() error {
		return s.Approvals.CheckBaseApprovals(ctx, b.ProjectID, b.RunID, b.BaseSHA, b.PolicyDigest, frozen.profileDigest, frozen.planDigest, frozen.bundleDigest)
	}
	if err := checkApproval(); err != nil {
		return Evidence{}, err
	}
	prepared, err := s.Preparer.Prepare(ctx, profile, workspace)
	if err != nil {
		return Evidence{}, err
	}
	if err := checkApproval(); err != nil {
		return Evidence{}, err
	}
	evidence := Evidence{BaseSHA: b.BaseSHA, WorkspaceDigest: b.WorkspaceDigest, PolicyDigest: b.PolicyDigest, PlanDigest: frozen.planDigest, BundleDigest: frozen.bundleDigest, DependencyDigest: prepared.Digest}
	evidence.Baseline, err = s.Verifier.Run(ctx, profile, workspace, prepared)
	if err != nil {
		return evidence, err
	}
	if len(evidence.Baseline) != len(profile.Checks) {
		return evidence, ErrBaseline
	}
	for _, check := range evidence.Baseline {
		if check.Status != goverify.Passed || !check.Stopped {
			return evidence, ErrBaseline
		}
	}
	if err := checkApproval(); err != nil {
		return evidence, err
	}
	evidence.Regression, err = s.Verifier.RunRegression(ctx, profile, workspace, prepared, frozen.files, frozen.probe)
	if err != nil {
		return evidence, err
	}
	if len(evidence.Regression) != 1 || !evidence.Regression[0].Stopped || !evidence.Regression[0].ExpectedFailure {
		return evidence, ErrRegression
	}
	if err := checkApproval(); err != nil {
		return evidence, err
	}
	evidence.Proven = true
	evidence.seal = sealEvidence(b, evidence)
	return evidence, nil
}

func digest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func isDigest(value string, size int) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == size && strings.ToLower(value) == value
}
