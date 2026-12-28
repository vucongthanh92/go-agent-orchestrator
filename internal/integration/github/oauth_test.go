package github

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type oauthTransport func(*http.Request) (*http.Response, error)

func (f oauthTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestOAuthProtocolOffline(t *testing.T) {
	for _, tc := range []struct {
		name, scope string
		status      int
		id          int
		want        bool
	}{
		{"minimal identity", "read:user", 200, 123, true},
		{"expanded repo scope", "read:user,repo", 200, 123, false},
		{"missing scope", "", 200, 123, false},
		{"provider failure", "read:user", 503, 123, false},
		{"invalid stable ID", "read:user", 200, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			callback := "http://127.0.0.1:8080/v1/ui/auth/github/callback"
			client := OAuth{ClientID: "synthetic-client", ClientSecret: "synthetic-secret", Callback: callback}
			authURL, _ := url.Parse(client.Authorize("state-value", "verifier-value"))
			q := authURL.Query()
			challenge := sha256.Sum256([]byte("verifier-value"))
			if authURL.Host != "github.com" || q.Get("scope") != "read:user" || q.Get("state") != "state-value" || q.Get("redirect_uri") != callback || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) || q.Has("client_secret") {
				t.Fatal("unsafe authorize contract")
			}
			calls := 0
			client.Transport = oauthTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				body := ""
				status := 200
				switch r.URL.String() {
				case "https://github.com/login/oauth/access_token":
					if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("client_secret") != "synthetic-secret" || r.Form.Get("code_verifier") != "verifier-value" || r.Form.Get("redirect_uri") != callback || r.Form.Get("code") != "synthetic-code" {
						t.Error("bad exchange contract")
					}
					status = tc.status
					body = `{"access_token":"synthetic-token","token_type":"bearer","scope":"` + tc.scope + `","expires_in":3600,"refresh_token":"synthetic-refresh-not-retained"}`
				case "https://api.github.com/user":
					if r.Header.Get("Authorization") != "Bearer synthetic-token" {
						t.Error("missing server credential")
					}
					if tc.id == 0 {
						body = `{"id":0,"login":"fixture"}`
					} else {
						body = `{"id":123,"login":"fixture"}`
					}
				default:
					t.Fatal("unexpected external endpoint")
				}
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			grant, err := client.Exchange(t.Context(), "synthetic-code", "verifier-value")
			if (err == nil) != tc.want {
				t.Fatalf("exchange outcome %v", err)
			}
			if tc.want && (grant.Identity.ID != 123 || grant.ExpiresAt == nil || calls != 2) {
				t.Fatal("missing verified identity or token expiry")
			}
		})
	}
}
func TestPublicRepositoryPolicyAndRedirects(t *testing.T) {
	valid := PublicRepository{ID: 7, FullName: "fixture/public", HTMLURL: "https://github.com/fixture/public", DefaultBranch: "main"}
	for _, tc := range []struct {
		name   string
		mutate func(*PublicRepository)
	}{
		{"private", func(r *PublicRepository) { r.Private = true }}, {"archived", func(r *PublicRepository) { r.Archived = true }}, {"disabled", func(r *PublicRepository) { r.Disabled = true }}, {"foreign host", func(r *PublicRepository) { r.HTMLURL = "https://evil.invalid/x" }}, {"no branch", func(r *PublicRepository) { r.DefaultBranch = "" }}, {"path injection", func(r *PublicRepository) { r.FullName = "fixture/../x" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := valid
			tc.mutate(&r)
			if r.Validate() == nil {
				t.Fatal("unsafe repository accepted")
			}
		})
	}
	calls := 0
	c := OAuth{Transport: oauthTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://evil.invalid/credential"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if _, err := c.Repository(t.Context(), "synthetic-token", 7); err == nil || calls != 1 {
		t.Fatal("credential-bearing redirect followed")
	}
	if _, err := c.Repositories(t.Context(), "synthetic-token", 0); err == nil {
		t.Fatal("invalid pagination accepted")
	}
}

func TestRepositoryPaginationSurvivesFilteredRows(t *testing.T) {
	rows := make([]PublicRepository, 50)
	for i := range rows {
		rows[i] = PublicRepository{ID: int64(i + 1), FullName: "fixture/public", HTMLURL: "https://github.com/fixture/public", DefaultBranch: "main", Archived: i == 0}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	client := OAuth{Transport: oauthTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("visibility") != "public" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "50" {
			t.Error("bad repository pagination")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})}
	page, err := client.Repositories(t.Context(), "synthetic-token", 2)
	if err != nil || len(page.Repositories) != 49 || !page.HasMore {
		t.Fatal("filtering incorrectly hid subsequent pages")
	}
}
