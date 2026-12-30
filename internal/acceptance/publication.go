//go:build darwin || linux

package acceptance

import (
	"slices"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
)

// DraftManifest is the durable representation of a sealed candidate.
type DraftManifest struct {
	Binding                                                                  Binding
	RepositoryID                                                             int64
	ProfileDigest, PlanDigest, BundleDigest, CandidateDigest, EvidenceDigest string
	Edits                                                                    []Edit
}

func (m DraftManifest) Digest() string { return digest(m) }

type DraftCandidate struct {
	manifest DraftManifest
}

func (c DraftCandidate) Manifest() (DraftManifest, error) {
	m := c.manifest
	if m.EvidenceDigest == "" {
		return DraftManifest{}, ErrProposal
	}
	m.Edits = slices.Clone(m.Edits)
	for i := range m.Edits {
		m.Edits[i].Contents = slices.Clone(m.Edits[i].Contents)
	}
	return m, nil
}

// DraftCandidate exports the exact changed files using the frozen plan's binding.
func (f Frozen) DraftCandidate(base, candidate checkout.Workspace, e CandidateEvidence) (DraftCandidate, error) {
	b := f.binding
	if !e.Verified || e.publicationSeal == "" || e.publicationSeal != digest([]any{b, e}) ||
		!base.VerifyDigest() || !candidate.VerifyDigest() || base.Digest != b.WorkspaceDigest ||
		base.CommitSHA != b.BaseSHA || candidate.Digest != e.WorkspaceDigest || base.RepositoryID != candidate.RepositoryID ||
		e.Base.PlanDigest != f.planDigest || e.Base.BundleDigest != f.bundleDigest {
		return DraftCandidate{}, ErrProposal
	}
	m := DraftManifest{Binding: b, RepositoryID: base.RepositoryID, ProfileDigest: f.profileDigest, PlanDigest: f.planDigest,
		BundleDigest: f.bundleDigest, CandidateDigest: e.CandidateDigest, EvidenceDigest: e.publicationSeal}
	for _, name := range e.ChangedPaths {
		body, ok := candidate.Files[name]
		m.Edits = append(m.Edits, Edit{Path: name, Contents: slices.Clone(body), Delete: !ok})
	}
	return DraftCandidate{manifest: m}, nil
}
