package github

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"time"
)

var ErrRepositoryRead = errors.New("GitHub repository read grant unavailable")
var errRepositoryApp = errors.New("GitHub App repository grant unavailable")

// RepositoryReader only mints single-repository Contents:read tokens.
// Neither the installation token nor the signing key leaves this adapter.
type RepositoryReader struct {
	app *repositoryApp
}

type repositoryApp struct {
	clientID string
	key      *rsa.PrivateKey
	http     OAuth
}

func NewRepositoryReader(clientID string, keyPEM []byte, transport http.RoundTripper) (*RepositoryReader, error) {
	app, err := newRepositoryApp(clientID, keyPEM, transport)
	if err != nil {
		return nil, ErrRepositoryRead
	}
	return &RepositoryReader{app: app}, nil
}

func newRepositoryApp(clientID string, keyPEM []byte, transport http.RoundTripper) (*repositoryApp, error) {
	block, _ := pem.Decode(keyPEM)
	if clientID == "" || block == nil || block.Type != "RSA PRIVATE KEY" {
		return nil, errRepositoryApp
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil || key.N.BitLen() < 2048 {
		return nil, errRepositoryApp
	}
	return &repositoryApp{clientID: clientID, key: key, http: OAuth{Transport: transport}}, nil
}

func (r *RepositoryReader) Repository(ctx context.Context, installationID, repositoryID int64) (PublicRepository, error) {
	repo, _, err := r.open(ctx, installationID, repositoryID)
	return repo, err
}

func (r *RepositoryReader) VerifyCommit(ctx context.Context, installationID, repositoryID int64, branch, sha string) error {
	repo, token, err := r.open(ctx, installationID, repositoryID)
	if err != nil {
		return err
	}
	return r.app.http.verifyReachability(ctx, token, repo, branch, sha)
}

func (r *RepositoryReader) open(ctx context.Context, installationID, repositoryID int64) (PublicRepository, string, error) {
	repo, token, err := r.app.open(ctx, installationID, repositoryID, map[string]string{"contents": "read"})
	if err != nil {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	return repo, token, nil
}

func (r *repositoryApp) open(ctx context.Context, installationID, repositoryID int64, permissions map[string]string) (PublicRepository, string, error) {
	if installationID <= 0 || repositoryID <= 0 {
		return PublicRepository{}, "", errRepositoryApp
	}
	now := time.Now()
	jwt, err := r.jwt(now)
	if err != nil {
		return PublicRepository{}, "", errRepositoryApp
	}
	body, err := json.Marshal(map[string]any{
		"repository_ids": []int64{repositoryID},
		"permissions":    permissions,
	})
	if err != nil {
		return PublicRepository{}, "", errRepositoryApp
	}
	var grant struct {
		Token       string            `json:"token"`
		Expires     time.Time         `json:"expires_at"`
		Permissions map[string]string `json:"permissions"`
	}
	endpoint := fmt.Sprintf("https://api.github.com/app/installations/%d/access_tokens", installationID)
	if err := r.http.doRequest(ctx, http.MethodPost, endpoint, jwt, "application/json", bytes.NewReader(body), http.StatusCreated, &grant); err != nil {
		return PublicRepository{}, "", errors.Join(errRepositoryApp, err)
	}
	if grant.Token == "" || !grant.Expires.After(time.Now()) {
		return PublicRepository{}, "", errRepositoryApp
	}
	for name, expected := range permissions {
		if grant.Permissions[name] != expected {
			return PublicRepository{}, "", errRepositoryApp
		}
	}
	for name, access := range grant.Permissions {
		if name == "metadata" && access == "read" {
			continue
		}
		if permissions[name] != access || access == "" {
			return PublicRepository{}, "", errRepositoryApp
		}
	}
	var scope struct {
		Total        int                `json:"total_count"`
		Repositories []PublicRepository `json:"repositories"`
	}
	err = r.http.request(ctx, http.MethodGet, "https://api.github.com/installation/repositories?per_page=2", grant.Token, nil, &scope)
	if err != nil {
		return PublicRepository{}, "", errors.Join(errRepositoryApp, err)
	}
	if scope.Total != 1 || len(scope.Repositories) != 1 {
		return PublicRepository{}, "", errRepositoryApp
	}
	repo := scope.Repositories[0]
	if repo.ID != repositoryID || repo.validate() != nil {
		return PublicRepository{}, "", errRepositoryApp
	}
	return repo, grant.Token, nil
}

func (r *repositoryApp) jwt(now time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{"iss": r.clientID, "iat": now.Add(-time.Minute).Unix(), "exp": now.Add(5 * time.Minute).Unix()})
	if err != nil {
		return "", err
	}
	encoding := base64.RawURLEncoding
	message := encoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encoding.EncodeToString(claims)
	sum := sha256.Sum256([]byte(message))
	signature, err := rsa.SignPKCS1v15(rand.Reader, r.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return message + "." + encoding.EncodeToString(signature), nil
}
