package github

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/inbox"
)

var ErrCommitUnverified = errors.New("commit is not reachable from the linked target branch")

var errGitHubNotFound = errors.New("GitHub resource not found")
var errResponseTooLarge = errors.New("GitHub response is too large")

var ErrLogin = errors.New("GitHub authorization unavailable; sign in again")
var ErrPublicRepository = errors.New("a valid public GitHub repository is required")

type Identity struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}
type PublicRepository struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	HTMLURL       string `json:"html_url"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Disabled      bool   `json:"disabled"`
	Archived      bool   `json:"archived"`
}

func (r PublicRepository) Validate() error {
	if r.Private {
		return ErrPublicRepository
	}
	return r.validate()
}

func (r PublicRepository) validate() error {
	if r.ID <= 0 || r.Disabled || r.Archived || !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(r.FullName) || r.HTMLURL != "https://github.com/"+r.FullName || strings.TrimSpace(r.DefaultBranch) == "" || len(r.DefaultBranch) > 255 {
		return ErrPublicRepository
	}
	return nil
}

type LoginGrant struct {
	Identity  Identity
	Token     string
	ExpiresAt *time.Time
}

// OAuth uses fixed official endpoints. Transport injection is for controlled offline tests.
// Redirects are never followed with a credential. No token/error response is logged.
type OAuth struct {
	ClientID, ClientSecret, Callback string
	Transport                        http.RoundTripper
}

func (o OAuth) Authorize(state, verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {o.ClientID}, "redirect_uri": {o.Callback}, "scope": {"read:user"}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "allow_signup": {"false"}}
	return "https://github.com/login/oauth/authorize?" + q.Encode()
}
func (o OAuth) request(ctx context.Context, method, endpoint, token string, form url.Values, out any) error {
	var body io.Reader
	contentType := ""
	if form != nil {
		body = strings.NewReader(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	}
	return o.doRequest(ctx, method, endpoint, token, contentType, body, http.StatusOK, out)
}

func (o OAuth) doRequest(ctx context.Context, method, endpoint, token, contentType string, body io.Reader, status int, out any) error {
	data, _, err := o.read(ctx, call{method: method, endpoint: endpoint, token: token, contentType: contentType, body: body, status: status, limit: 2 << 20, timeout: 6 * time.Second})
	if err != nil {
		return err
	}
	if json.Unmarshal(data, out) != nil {
		return ErrLogin
	}
	return nil
}

type call struct {
	method, endpoint, token, contentType string
	body                                 io.Reader
	status                               int
	limit                                int64
	timeout                              time.Duration
}

func (o OAuth) read(ctx context.Context, c call) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, c.method, c.endpoint, c.body)
	if err != nil {
		return nil, nil, ErrLogin
	}
	req.Header.Set("Accept", "application/json")
	if c.contentType != "" {
		req.Header.Set("Content-Type", c.contentType)
	}
	if c.contentType != "application/x-www-form-urlencoded" {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	}
	req.Header.Set("User-Agent", "go-agent-orchestrator")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	client := &http.Client{Transport: o.Transport, Timeout: c.timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, nil, ErrLogin
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || (res.StatusCode == http.StatusForbidden && (res.Header.Get("Retry-After") != "" || res.Header.Get("X-RateLimit-Remaining") == "0")) {
		return nil, nil, errors.Join(ErrLogin, inbox.ProviderRetry(res.Header, time.Now()))
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, nil, errors.Join(ErrLogin, errGitHubNotFound)
	}
	if res.StatusCode != c.status {
		return nil, nil, ErrLogin
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, c.limit+1))
	if err != nil {
		return nil, nil, ErrLogin
	}
	if int64(len(data)) > c.limit {
		return nil, nil, errors.Join(ErrLogin, errResponseTooLarge)
	}
	return data, res.Header, nil
}
func (o OAuth) Exchange(ctx context.Context, code, verifier string) (LoginGrant, error) {
	var result struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Scope       string `json:"scope"`
		Error       string `json:"error"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	err := o.request(ctx, "POST", "https://github.com/login/oauth/access_token", "", url.Values{"client_id": {o.ClientID}, "client_secret": {o.ClientSecret}, "redirect_uri": {o.Callback}, "code": {code}, "code_verifier": {verifier}}, &result)
	if err != nil || result.Error != "" || result.AccessToken == "" || len(result.AccessToken) > 4096 || !strings.EqualFold(result.TokenType, "bearer") || result.Scope != "read:user" || result.ExpiresIn < 0 {
		return LoginGrant{}, ErrLogin
	}
	// Expiring tokens are supported by requiring a fresh interactive login after expiry.
	// Refresh grants are deliberately not retained in this first local slice.
	grant := LoginGrant{Token: result.AccessToken}
	if result.ExpiresIn > 0 {
		until := time.Now().Add(time.Duration(min(result.ExpiresIn, 86400)) * time.Second)
		grant.ExpiresAt = &until
	}
	if o.request(ctx, "GET", "https://api.github.com/user", grant.Token, nil, &grant.Identity) != nil || grant.Identity.ID <= 0 || !regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`).MatchString(grant.Identity.Login) {
		return LoginGrant{}, ErrLogin
	}
	return grant, nil
}

type RepositoryPage struct {
	Repositories []PublicRepository `json:"repositories"`
	HasMore      bool               `json:"has_more"`
}

func (o OAuth) Repositories(ctx context.Context, token string, page int) (RepositoryPage, error) {
	result := RepositoryPage{Repositories: []PublicRepository{}}
	if page < 1 || page > 1000 {
		return result, ErrPublicRepository
	}
	rows := []PublicRepository{}
	err := o.request(ctx, "GET", fmt.Sprintf("https://api.github.com/user/repos?visibility=public&sort=full_name&per_page=50&page=%d", page), token, nil, &rows)
	if err != nil {
		return result, err
	}
	if len(rows) > 50 {
		return result, ErrPublicRepository
	}
	result.HasMore = len(rows) == 50 && page < 1000
	for _, row := range rows {
		if row.Validate() == nil {
			result.Repositories = append(result.Repositories, row)
		}
	}
	return result, nil
}
func (o OAuth) Repository(ctx context.Context, token string, id int64) (PublicRepository, error) {
	var row PublicRepository
	if id <= 0 {
		return row, ErrPublicRepository
	}
	if err := o.request(ctx, "GET", fmt.Sprintf("https://api.github.com/repositories/%d", id), token, nil, &row); err != nil {
		return row, err
	}
	if row.ID != id {
		return row, ErrPublicRepository
	}
	return row, row.Validate()
}

// VerifyCommit requires the exact SHA to be reachable from the linked target
// branch. GitHub can otherwise resolve fork commits by SHA in the repo network.
func (o OAuth) VerifyCommit(ctx context.Context, token string, repositoryID int64, branch, sha string) error {
	repository, err := o.Repository(ctx, token, repositoryID)
	if err != nil {
		return err
	}
	return o.verifyReachability(ctx, token, repository, branch, sha)
}

func (o OAuth) verifyReachability(ctx context.Context, token string, repository PublicRepository, branch, sha string) error {
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(sha) || branch == "" || strings.Contains(branch, ":") {
		return ErrCommitUnverified
	}
	var comparison struct {
		Status    string `json:"status"`
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	endpoint := "https://api.github.com/repos/" + repository.FullName + "/compare/" + sha + "..." + url.PathEscape("refs/heads/"+branch) + "?per_page=1"
	if err := o.request(ctx, "GET", endpoint, token, nil, &comparison); err != nil {
		if errors.Is(err, errGitHubNotFound) {
			return ErrCommitUnverified
		}
		return err
	}
	if comparison.MergeBase.SHA != sha || (comparison.Status != "identical" && comparison.Status != "ahead") {
		return ErrCommitUnverified
	}
	return nil
}
