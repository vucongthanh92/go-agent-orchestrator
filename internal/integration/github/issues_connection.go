package github

import (
	"context"
	"errors"
	"net/http"
)

var ErrIssuesUnavailable = errors.New("GitHub Issues connection unavailable")

func (o OAuth) VerifyPublicIssues(ctx context.Context, token string, repoID int64) error {
	repo, err := o.Repository(ctx, token, repoID)
	if err != nil {
		return ErrIssuesUnavailable
	}
	return o.verifyIssues(ctx, token, repo)
}

func (r *RepositoryReader) VerifyIssues(ctx context.Context, installationID, repoID int64) error {
	repo, token, err := r.app.open(ctx, installationID, repoID, map[string]string{"issues": "read"})
	if err != nil {
		return ErrIssuesUnavailable
	}
	return r.app.http.verifyIssues(ctx, token, repo)
}

func (o OAuth) verifyIssues(ctx context.Context, token string, repo PublicRepository) error {
	var issues []struct{}
	if err := o.request(ctx, http.MethodGet, "https://api.github.com/repos/"+repo.FullName+"/issues?state=all&per_page=1", token, nil, &issues); err != nil || issues == nil {
		return ErrIssuesUnavailable
	}
	return nil
}
