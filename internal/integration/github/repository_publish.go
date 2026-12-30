package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
)

var ErrRepositoryPublish = errors.New("GitHub repository publish grant unavailable")

// RepositoryPublishVerifier verifies the grant without exposing a write token or
// invoking the publisher. The publication workflow owns its own approval gate.
type RepositoryPublishVerifier struct {
	app *repositoryApp
}

func NewRepositoryPublishVerifier(clientID string, keyPEM []byte, read *RepositoryReader, transport http.RoundTripper) (*RepositoryPublishVerifier, error) {
	app, err := newRepositoryApp(clientID, keyPEM, transport)
	if err != nil {
		return nil, ErrRepositoryPublish
	}
	if read != nil && (read.app.clientID == app.clientID || read.app.key.N.Cmp(app.key.N) == 0) {
		return nil, errors.New("GitHub publish app must use a different client and key from the read app")
	}
	return &RepositoryPublishVerifier{app: app}, nil
}

func (v *RepositoryPublishVerifier) Verify(ctx context.Context, installationID, repositoryID int64) error {
	_, _, err := v.app.open(ctx, installationID, repositoryID, map[string]string{"contents": "write", "pull_requests": "write"})
	if err != nil {
		return ErrRepositoryPublish
	}
	return nil
}

// OpenDraftRepository is used only by the trusted draft publisher, after
// authorization. It keeps the revalidated installation token inside the adapter.
func (v *RepositoryPublishVerifier) OpenDraftRepository(ctx context.Context, installationID, repositoryID int64, repository string) (API, error) {
	repo, token, err := v.app.open(ctx, installationID, repositoryID, map[string]string{"contents": "write", "pull_requests": "write"})
	if err != nil || repo.FullName != repository {
		return nil, ErrRepositoryPublish
	}
	return draftAPI{http: v.app.http, root: "repos/" + repository, token: token}, nil
}

type draftAPI struct {
	http        OAuth
	root, token string
}

func (a draftAPI) Call(ctx context.Context, method, endpoint string, input, output any) error {
	suffix, ok := strings.CutPrefix(endpoint, a.root+"/")
	u, err := url.Parse(suffix)
	if !ok || err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" || path.Clean(u.Path) != u.Path || strings.HasPrefix(u.Path, "/") {
		return ErrRepositoryPublish
	}
	switch method {
	case http.MethodGet:
		if input != nil || !(strings.HasPrefix(u.Path, "commits/") || strings.HasPrefix(u.Path, "git/matching-refs/heads/gao/run-") || u.Path == "pulls") {
			return ErrRepositoryPublish
		}
		return a.http.request(ctx, method, "https://api.github.com/"+endpoint, a.token, nil, output)
	case http.MethodPost:
		if u.RawQuery != "" || !slices.Contains([]string{"git/blobs", "git/trees", "git/commits", "git/refs", "pulls"}, u.Path) || input == nil {
			return ErrRepositoryPublish
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return ErrRepositoryPublish
		}
		return a.http.doRequest(ctx, method, "https://api.github.com/"+endpoint, a.token, "application/json", bytes.NewReader(raw), http.StatusCreated, output)
	default:
		return ErrRepositoryPublish
	}
}
