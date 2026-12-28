package httpapi

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/auth"
	gh "github.com/vucongthanh92/go-agent-orchestrator/internal/integration/github"
	"gorm.io/gorm"
)

func TestGitHubUIRejectsUntrustedBoundary(t *testing.T) {
	vault, _ := auth.NewVault(bytes.Repeat([]byte{1}, 32))
	cfg := GitHubUIConfig{Local: LocalUIConfig{Origin: "http://127.0.0.1:8080"}, Callback: "http://127.0.0.1:8080" + callbackPath, Login: gh.OAuth{}, Vault: vault}
	handler, err := NewGitHubUI(&gorm.DB{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, host, origin, site string }{
		{"foreign host", "evil.invalid", "http://127.0.0.1:8080", ""},
		{"wrong port", "127.0.0.1:9999", "http://127.0.0.1:8080", ""},
		{"missing origin", "127.0.0.1:8080", "", ""},
		{"foreign origin", "127.0.0.1:8080", "https://evil.invalid", ""},
		{"cross-site request", "127.0.0.1:8080", "http://127.0.0.1:8080", "cross-site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://127.0.0.1:8080/v1/ui/auth/github/start", strings.NewReader(`{}`))
			r.Host = tc.host
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatalf("boundary status %d", w.Code)
			}
		})
	}
	for _, callback := range []string{"https://evil.invalid" + callbackPath, "http://127.0.0.1:8080/wrong", "http://localhost:8080" + callbackPath, "http://127.0.0.1:8080" + callbackPath + "?return=https://evil.invalid"} {
		cfg.Callback = callback
		if _, err := NewGitHubUI(&gorm.DB{}, cfg); err == nil {
			t.Fatal("unsafe callback accepted")
		}
	}
}

func TestGitHubCallbackRejectsMalformedStateWithoutExchange(t *testing.T) {
	vault, _ := auth.NewVault(bytes.Repeat([]byte{1}, 32))
	handler, err := NewGitHubUI(&gorm.DB{}, GitHubUIConfig{Local: LocalUIConfig{Origin: "http://127.0.0.1:8080"}, Callback: "http://127.0.0.1:8080" + callbackPath, Login: gh.OAuth{}, Vault: vault})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"code=unbound", "state=short&code=unbound", "state=a&state=b&code=unbound", "state=a&code=x&code=y", "state=a&code=x&error=access_denied", "state=%zz"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8080"+callbackPath+"?"+query, nil)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 303 || w.Header().Get("Location") != "http://127.0.0.1:8080/login?result=invalid" {
			t.Fatalf("unbound callback accepted: status %d", w.Code)
		}
	}
}
