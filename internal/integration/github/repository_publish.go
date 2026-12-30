package github

import (
	"context"
	"errors"
	"net/http"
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
