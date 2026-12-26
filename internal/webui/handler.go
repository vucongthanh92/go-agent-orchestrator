// Package webui serves built static assets without changing API authority.
package webui

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// New returns an optional SPA boundary. API and health routes always reach the
// supplied API handler, including unknown /v1 paths; they never return index.html.
func New(api http.Handler, assets fs.FS) (http.Handler, error) {
	if api == nil || assets == nil {
		return nil, errors.New("API handler and web assets are required")
	}
	if info, err := fs.Stat(assets, "index.html"); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("built web index missing")
	}
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/v1" || strings.HasPrefix(p, "/v1/") || p == "/healthz" || p == "/readyz" {
			api.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(p, "/")
		if name != "" && (!fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00")) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; form-action 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-cache")
		if name != "" {
			if info, err := fs.Stat(assets, name); err == nil {
				if !info.Mode().IsRegular() {
					http.NotFound(w, r)
					return
				}
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		// Clone before selecting index so middleware does not observe a mutated URL.
		index := r.Clone(r.Context())
		u := *r.URL
		index.URL = &u
		index.URL.Path = "/"
		files.ServeHTTP(w, index)
	}), nil
}
