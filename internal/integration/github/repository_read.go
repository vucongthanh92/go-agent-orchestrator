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

// RepositoryReader only mints single-repository Contents:read tokens.
// Neither the installation token nor the signing key leaves this adapter.
type RepositoryReader struct {
	clientID string
	key      *rsa.PrivateKey
	http     OAuth
}

func NewRepositoryReader(clientID string, keyPEM []byte, transport http.RoundTripper) (*RepositoryReader, error) {
	block, _ := pem.Decode(keyPEM)
	if clientID == "" || block == nil || block.Type != "RSA PRIVATE KEY" {
		return nil, ErrRepositoryRead
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil || key.N.BitLen() < 2048 {
		return nil, ErrRepositoryRead
	}
	return &RepositoryReader{clientID: clientID, key: key, http: OAuth{Transport: transport}}, nil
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
	return r.http.verifyReachability(ctx, token, repo, branch, sha)
}

func (r *RepositoryReader) open(ctx context.Context, installationID, repositoryID int64) (PublicRepository, string, error) {
	if installationID <= 0 || repositoryID <= 0 {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	now := time.Now()
	jwt, err := r.jwt(now)
	if err != nil {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	body, err := json.Marshal(map[string]any{
		"repository_ids": []int64{repositoryID},
		"permissions":    map[string]string{"contents": "read"},
	})
	if err != nil {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	var grant struct {
		Token       string            `json:"token"`
		Expires     time.Time         `json:"expires_at"`
		Permissions map[string]string `json:"permissions"`
	}
	endpoint := fmt.Sprintf("https://api.github.com/app/installations/%d/access_tokens", installationID)
	if err := r.http.doRequest(ctx, http.MethodPost, endpoint, jwt, "application/json", bytes.NewReader(body), http.StatusCreated, &grant); err != nil {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	if grant.Token == "" || !grant.Expires.After(time.Now()) || grant.Permissions["contents"] != "read" {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	for name, access := range grant.Permissions {
		if (name != "contents" && name != "metadata") || access != "read" {
			return PublicRepository{}, "", ErrRepositoryRead
		}
	}
	var scope struct {
		Total        int                `json:"total_count"`
		Repositories []PublicRepository `json:"repositories"`
	}
	err = r.http.request(ctx, http.MethodGet, "https://api.github.com/installation/repositories?per_page=2", grant.Token, nil, &scope)
	if err != nil || scope.Total != 1 || len(scope.Repositories) != 1 {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	repo := scope.Repositories[0]
	if repo.ID != repositoryID || repo.validate() != nil {
		return PublicRepository{}, "", ErrRepositoryRead
	}
	return repo, grant.Token, nil
}

func (r *RepositoryReader) jwt(now time.Time) (string, error) {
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
