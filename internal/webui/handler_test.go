package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPABoundaryPreservesAPIAndMissingAssets(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("<html>preview shell</html>")}, "assets/app-hash.js": {Data: []byte("export const ready=true")}}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(418)
		_, _ = w.Write([]byte("api:" + r.URL.Path))
	})
	handler, err := New(api, assets)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		code         int
		contains     string
	}{
		{"GET", "/", 200, "preview shell"}, {"GET", "/runs/preview-credit-01", 200, "preview shell"},
		{"GET", "/v1/runs/unknown", 418, "api:/v1/runs/unknown"}, {"POST", "/v1/runs/unknown/approvals", 418, "api:"},
		{"GET", "/v1", 418, "api:/v1"}, {"GET", "/healthz", 418, "api:/healthz"}, {"GET", "/readyz", 418, "api:/readyz"},
		{"GET", "/assets/missing.js", 404, "404"}, {"GET", "/missing.css", 404, "404"}, {"GET", "/assets", 404, "404"},
		{"GET", "/../private", 404, "404"}, {"GET", "/assets/../private", 404, "404"}, {"POST", "/learn", 405, "method not allowed"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(tc.method, tc.path, nil)
			handler.ServeHTTP(w, r)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
	for _, p := range []string{"/", "/runs/preview-credit-01", "/assets/app-hash.js"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("HEAD", p, nil)
		handler.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.Len() != 0 {
			t.Fatal("HEAD failed", p, w.Code, w.Body)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Fatal("missing asset CSP")
		}
		want := "no-cache"
		if strings.HasPrefix(p, "/assets/") {
			want = "public, max-age=31536000, immutable"
		}
		if w.Header().Get("Cache-Control") != want {
			t.Fatal("wrong cache policy", p)
		}
	}
}
