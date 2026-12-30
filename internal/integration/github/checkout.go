package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/checkout"
)

const (
	// GitHub documents 7 MB as the limit of a recursive tree.
	maxTreeResponse = 8 << 20
	archiveTimeout  = 60 * time.Second
)

var objectID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Checkout exports a commit of a public repository.
func (o OAuth) Checkout(ctx context.Context, token string, request checkout.Request) (checkout.Workspace, error) {
	repository, err := o.Repository(ctx, token, request.RepositoryID)
	if err != nil {
		return checkout.Workspace{}, errors.Join(checkout.ErrAccess, err)
	}
	return o.export(ctx, token, repository, request)
}

// Checkout exports a commit through a single-repository Contents:read token.
func (r *RepositoryReader) Checkout(ctx context.Context, installationID int64, request checkout.Request) (checkout.Workspace, error) {
	repository, token, err := r.open(ctx, installationID, request.RepositoryID)
	if err != nil {
		return checkout.Workspace{}, errors.Join(checkout.ErrAccess, err)
	}
	return r.app.http.export(ctx, token, repository, request)
}

func (o OAuth) export(ctx context.Context, token string, repository PublicRepository, request checkout.Request) (checkout.Workspace, error) {
	if err := o.verifyReachability(ctx, token, repository, request.Branch, request.CommitSHA); err != nil {
		if errors.Is(err, ErrCommitUnverified) {
			return checkout.Workspace{}, err
		}
		return checkout.Workspace{}, errors.Join(checkout.ErrAccess, err)
	}
	api := "https://api.github.com/repos/" + repository.FullName
	var commit struct {
		SHA  string `json:"sha"`
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := o.request(ctx, http.MethodGet, api+"/git/commits/"+request.CommitSHA, token, nil, &commit); err != nil {
		return checkout.Workspace{}, errors.Join(checkout.ErrAccess, err)
	}
	if commit.SHA != request.CommitSHA || !objectID.MatchString(commit.Tree.SHA) {
		return checkout.Workspace{}, ErrCommitUnverified
	}

	raw, _, err := o.read(ctx, call{method: http.MethodGet, endpoint: api + "/git/trees/" + commit.Tree.SHA + "?recursive=1", token: token, status: http.StatusOK, limit: maxTreeResponse, timeout: archiveTimeout})
	if errors.Is(err, errResponseTooLarge) {
		return checkout.Workspace{}, checkout.Reject("the file list is too large")
	}
	if err != nil {
		return checkout.Workspace{}, errors.Join(checkout.ErrAccess, err)
	}
	var listing struct {
		SHA       string           `json:"sha"`
		Truncated bool             `json:"truncated"`
		Tree      []checkout.Entry `json:"tree"`
	}
	if json.Unmarshal(raw, &listing) != nil {
		return checkout.Workspace{}, checkout.ErrAccess
	}
	if listing.SHA != commit.Tree.SHA {
		return checkout.Workspace{}, ErrCommitUnverified
	}
	if listing.Truncated {
		return checkout.Workspace{}, checkout.Reject("the file list is too large")
	}
	tree, err := checkout.CheckTree(request, commit.Tree.SHA, listing.Tree)
	if err != nil {
		return checkout.Workspace{}, err
	}

	archive, err := o.archive(ctx, token, api+"/tarball/"+request.CommitSHA, tree.MaxArchive())
	if err != nil {
		return checkout.Workspace{}, err
	}
	return tree.Unpack(archive)
}

// archive follows the one documented redirect by hand. The GitHub token goes
// to the API only. The redirect URL can hold a temporary token, so errors
// never include it.
func (o OAuth) archive(ctx context.Context, token, endpoint string, limit int64) ([]byte, error) {
	_, header, err := o.read(ctx, call{method: http.MethodGet, endpoint: endpoint, token: token, status: http.StatusFound, limit: 64 << 10, timeout: 6 * time.Second})
	if err != nil {
		return nil, errors.Join(checkout.ErrAccess, err)
	}
	location, err := url.Parse(header.Get("Location"))
	if err != nil || location.Scheme != "https" || location.Host != "codeload.github.com" || location.User != nil {
		return nil, checkout.ErrAccess
	}
	data, _, err := o.read(ctx, call{method: http.MethodGet, endpoint: location.String(), status: http.StatusOK, limit: limit, timeout: archiveTimeout})
	if errors.Is(err, errResponseTooLarge) {
		return nil, checkout.Reject("the source archive is too large")
	}
	if err != nil {
		return nil, errors.Join(checkout.ErrAccess, err)
	}
	return data, nil
}
