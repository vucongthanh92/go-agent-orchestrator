//go:build darwin || linux

package acceptance

import (
	"bytes"
	"context"
	"errors"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/execution"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/goverify"
	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

var ErrCandidateScope = errors.New("candidate changes violate the approved scope")
var ErrRepeatedCandidate = errors.New("repair repeated a previously verified input")
var ErrRepairLimit = errors.New("candidate repair limit exhausted")
var ErrCandidateCheck = errors.New("candidate verification cannot be repaired automatically")
var ErrReview = errors.New("review verdict does not match the verified candidate")

type Edit struct {
	Path     string
	Contents []byte
	Delete   bool
}

// CandidateInput exposes copies only. Reviewers return a verdict, never edits.
type CandidateInput struct {
	digest  string
	files   map[string][]byte
	changed []string
}

func (v CandidateInput) Digest() string { return v.digest }
func (v CandidateInput) Paths() []string {
	names := make([]string, 0, len(v.files))
	for name := range v.files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (v CandidateInput) ChangedPaths() []string { return slices.Clone(v.changed) }
func (v CandidateInput) File(name string) ([]byte, bool) {
	data, ok := v.files[name]
	return slices.Clone(data), ok
}

type Development struct {
	Edits   []Edit
	Stopped bool // confirmed by the trusted Developer adapter
}

type Review struct {
	CandidateDigest string
	Approved        bool
	Feedback        string
}

type Developer interface {
	Propose(context.Context, CandidateInput, string) (Development, error)
}

type Reviewer interface {
	Review(context.Context, CandidateInput) (Review, error)
}

type CandidateEvidence struct {
	Base            Evidence
	CandidateDigest string
	WorkspaceDigest string
	ChangedPaths    []string
	Checks          []goverify.Check
	Regression      []goverify.Check
	Review          Review
	Repairs         int
	Verified        bool
	publicationSeal string
}

func sealEvidence(binding Binding, e Evidence) string {
	return digest([]any{binding, e})
}

func (s Service) RunCandidate(ctx context.Context, frozen Frozen, profile execution.Profile, base checkout.Workspace, proof Evidence, developer Developer, reviewer Reviewer) (checkout.Workspace, CandidateEvidence, error) {
	result := CandidateEvidence{Base: proof}
	b := frozen.binding
	if developer == nil || reviewer == nil || s.Approvals == nil || !proof.Proven || proof.seal == "" || proof.seal != sealEvidence(b, proof) ||
		frozen.profileDigest != digest(profile) || frozen.bundleDigest != digest([]any{frozen.planDigest, frozen.files}) ||
		!base.VerifyDigest() || base.Digest != b.WorkspaceDigest || base.CommitSHA != b.BaseSHA ||
		proof.PlanDigest != frozen.planDigest || proof.BundleDigest != frozen.bundleDigest || len(frozen.changePaths) == 0 {
		return checkout.Workspace{}, result, ErrProposal
	}
	authorize := func() error {
		return s.Approvals.CheckBaseApprovals(ctx, b.ProjectID, b.RunID, b.BaseSHA, b.PolicyDigest, frozen.profileDigest, frozen.planDigest, frozen.bundleDigest)
	}
	view := CandidateInput{digest: base.Digest, files: base.Files}
	feedback := ""
	seenCandidates := map[string]bool{}
	for attempt := 0; attempt <= profile.Limits.MaxRepairs; attempt++ {
		result = CandidateEvidence{Base: proof, Repairs: attempt}
		if err := authorize(); err != nil {
			return checkout.Workspace{}, result, err
		}
		proposal, err := developer.Propose(ctx, view, feedback)
		if !proposal.Stopped {
			return checkout.Workspace{}, result, errors.Join(err, sandbox.ErrStopUnconfirmed)
		}
		if err != nil {
			return checkout.Workspace{}, result, err
		}
		candidate, changed, err := buildCandidate(base, view.files, profile, frozen, proposal.Edits)
		if err != nil {
			return checkout.Workspace{}, result, err
		}
		result.WorkspaceDigest = candidate.Digest
		result.CandidateDigest = digest([]string{proof.seal, candidate.Digest})
		if seenCandidates[result.CandidateDigest] {
			return checkout.Workspace{}, result, ErrRepeatedCandidate
		}
		seenCandidates[result.CandidateDigest] = true
		result.ChangedPaths = changed
		view = CandidateInput{digest: result.CandidateDigest, files: candidate.Files, changed: changed}
		if err := authorize(); err != nil {
			return checkout.Workspace{}, result, err
		}
		prepared, err := s.Preparer.Prepare(ctx, profile, candidate)
		if err != nil {
			return checkout.Workspace{}, result, err
		}
		if prepared.Digest != proof.DependencyDigest {
			return checkout.Workspace{}, result, goverify.ErrDependency
		}
		result.Checks, err = s.Verifier.Run(ctx, profile, candidate, prepared)
		if err != nil {
			return checkout.Workspace{}, result, err
		}
		if !passedChecks(result.Checks, len(profile.Checks)) {
			if !repairable(result.Checks) {
				return checkout.Workspace{}, result, ErrCandidateCheck
			}
			feedback = "Approved checks failed."
			continue
		}
		if err := authorize(); err != nil {
			return checkout.Workspace{}, result, err
		}
		result.Regression, err = s.Verifier.RunRegression(ctx, profile, candidate, prepared, frozen.files, frozen.probe)
		if err != nil {
			return checkout.Workspace{}, result, err
		}
		if !passedChecks(result.Regression, 1) || !result.Regression[0].PassedRegression {
			if !repairable(result.Regression) {
				return checkout.Workspace{}, result, ErrCandidateCheck
			}
			feedback = "The frozen regression did not pass."
			continue
		}
		if err := authorize(); err != nil {
			return checkout.Workspace{}, result, err
		}
		result.Review, err = reviewer.Review(ctx, view)
		if err != nil {
			return checkout.Workspace{}, result, err
		}
		if result.Review.CandidateDigest != result.CandidateDigest || len(result.Review.Feedback) > 4096 {
			return checkout.Workspace{}, result, ErrReview
		}
		if !result.Review.Approved {
			feedback = result.Review.Feedback
			continue
		}
		if err := authorize(); err != nil {
			return checkout.Workspace{}, result, err
		}
		result.Verified = true
		result.publicationSeal = digest([]any{b, result})
		return candidate, result, nil
	}
	return checkout.Workspace{}, result, ErrRepairLimit
}

func passedChecks(checks []goverify.Check, count int) bool {
	if len(checks) != count {
		return false
	}
	for _, check := range checks {
		if !check.Stopped || check.Status != goverify.Passed {
			return false
		}
	}
	return true
}

func repairable(checks []goverify.Check) bool {
	if len(checks) == 0 {
		return false
	}
	for _, check := range checks {
		if !check.Stopped {
			return false
		}
		switch check.Status {
		case goverify.Passed, goverify.TestFailed, goverify.BuildFailed, goverify.CheckFailed:
		default:
			return false
		}
	}
	return true
}

func candidatePath(profile execution.Profile, name string) bool {
	if name != "." && (!sandbox.SafePath(name) || execution.Protected(name) || name == ".gao-verifier" || strings.HasPrefix(name, ".gao-verifier/")) {
		return false
	}
	for _, denied := range profile.DeniedPaths {
		if covers(denied, name) {
			return false
		}
	}
	for _, allowed := range profile.AllowedPaths {
		if covers(allowed, name) {
			return true
		}
	}
	return false
}

func covers(dir, name string) bool {
	return dir == "." || dir == name || strings.HasPrefix(name, dir+"/")
}

func buildCandidate(base checkout.Workspace, current map[string][]byte, profile execution.Profile, frozen Frozen, edits []Edit) (checkout.Workspace, []string, error) {
	if len(edits) == 0 || len(edits) > profile.Limits.MaxFiles {
		return checkout.Workspace{}, nil, ErrCandidateScope
	}
	next := make(map[string][]byte, len(current)+len(edits))
	for name, data := range current {
		next[name] = data
	}
	seen := make(map[string]bool, len(edits))
	for _, edit := range edits {
		name := edit.Path
		_, test := frozen.files[name]
		if name == "." || seen[name] || test || !candidatePath(profile, name) || strings.HasSuffix(name, "_test.go") || slices.Contains(base.OmittedLinks, name) ||
			slices.Contains(base.Executables, name) || slices.Contains([]string{"go.mod", "go.sum", "go.work", "go.work.sum"}, path.Base(name)) {
			return checkout.Workspace{}, nil, ErrCandidateScope
		}
		if !slices.Contains(frozen.changePaths, name) {
			return checkout.Workspace{}, nil, ErrCandidateScope
		}
		seen[name] = true
		if edit.Delete {
			if _, exists := next[name]; !exists || len(edit.Contents) != 0 {
				return checkout.Workspace{}, nil, ErrCandidateScope
			}
			delete(next, name)
		} else {
			next[name] = edit.Contents
		}
	}
	var total int64
	changed := []string{}
	for name, data := range next {
		if int64(len(data)) > profile.Limits.MaxBytes-total {
			return checkout.Workspace{}, nil, ErrCandidateScope
		}
		total += int64(len(data))
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			_, exists := next[parent]
			if exists || slices.Contains(base.OmittedLinks, parent) {
				return checkout.Workspace{}, nil, ErrCandidateScope
			}
		}
		if old, ok := base.Files[name]; !ok || !bytes.Equal(old, data) {
			changed = append(changed, name)
		}
	}
	for name := range base.Files {
		if _, ok := next[name]; !ok {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 || len(next) > min(profile.Limits.MaxFiles, sandbox.MaxEntries) || total > sandbox.MaxInputBytes {
		return checkout.Workspace{}, nil, ErrCandidateScope
	}
	sort.Strings(changed)
	candidate, err := base.WithCandidateFiles(next)
	return candidate, changed, err
}
