package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestLocalUIRejectsUntrustedBrowserRequests(t *testing.T) {
	h, err := NewLocalUI(&gorm.DB{}, LocalUIConfig{Origin: "http://127.0.0.1:8080"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, host, origin, site string }{
		{"DNS rebinding", "evil.invalid", "http://127.0.0.1:8080", ""},
		{"host userinfo", "evil@127.0.0.1:8080", "http://127.0.0.1:8080", ""},
		{"foreign origin", "127.0.0.1:8080", "https://evil.invalid", ""},
		{"missing origin", "127.0.0.1:8080", "", ""},
		{"cross-site fetch", "127.0.0.1:8080", "http://127.0.0.1:8080", "cross-site"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://127.0.0.1:8080/v1/ui/session", strings.NewReader(`{}`))
			r.Host = tc.host
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatalf("unsafe request status %d", w.Code)
			}
		})
	}
	for _, origin := range []string{"https://cloud.example.invalid", "http://evil.invalid", "http://user@127.0.0.1:8080", "http://127.0.0.1:8080/path"} {
		if _, err := NewLocalUI(&gorm.DB{}, LocalUIConfig{Origin: origin}); err == nil {
			t.Fatalf("non-local origin accepted %s", origin)
		}
	}
}
