package checkout

import (
	"context"
	"errors"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/runner/sandbox"
)

// ErrNotReady means that the run may not read source now.
var ErrNotReady = errors.New("run is not ready for checkout")

// Source is what a run is bound to. It is comparable on purpose.
type Source struct {
	UserID             string
	RepositoryID       int64
	ReadInstallationID int64
	Branch             string
	BaseSHA            string
	PolicyDigest       string
	MaxFiles           int
	MaxBytes           int64
}

type Store interface {
	CheckoutSource(ctx context.Context, project, run string) (Source, error)
	Credential(ctx context.Context, user string) (string, error)
}

// PublicReader reads a public repository with the owner's sign-in.
type PublicReader interface {
	Checkout(ctx context.Context, token string, request Request) (Workspace, error)
}

// InstallationReader reads one repository through a read-only App grant.
type InstallationReader interface {
	Checkout(ctx context.Context, installationID int64, request Request) (Workspace, error)
}

type Service struct {
	Store   Store
	GitHub  PublicReader
	ReadApp InstallationReader // leave unset without a read App; never store a nil pointer
}

// Run exports the base commit of one run.
func (s Service) Run(ctx context.Context, project, run string) (Workspace, error) {
	source, err := s.Store.CheckoutSource(ctx, project, run)
	if err != nil {
		return Workspace{}, err
	}
	workspace, err := s.fetch(ctx, source)
	if err != nil {
		return Workspace{}, err
	}
	// Access, policy or cancellation can change during the download.
	current, err := s.Store.CheckoutSource(ctx, project, run)
	if err != nil {
		return Workspace{}, err
	}
	if current != source {
		return Workspace{}, ErrNotReady
	}
	return workspace, nil
}

func (s Service) fetch(ctx context.Context, source Source) (Workspace, error) {
	request := Request{
		RepositoryID: source.RepositoryID,
		Branch:       source.Branch,
		CommitSHA:    source.BaseSHA,
		MaxFiles:     min(source.MaxFiles, sandbox.MaxEntries),
		MaxBytes:     min(source.MaxBytes, sandbox.MaxInputBytes),
	}
	if source.ReadInstallationID > 0 {
		if s.ReadApp == nil {
			return Workspace{}, ErrAccess
		}
		return s.ReadApp.Checkout(ctx, source.ReadInstallationID, request)
	}
	token, err := s.Store.Credential(ctx, source.UserID)
	if err != nil {
		return Workspace{}, errors.Join(ErrAccess, err)
	}
	return s.GitHub.Checkout(ctx, token, request)
}
