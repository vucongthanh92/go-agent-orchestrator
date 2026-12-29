package main

import (
	"strings"
	"testing"
)

func TestListenAddress(t *testing.T) {
	for _, tc := range []struct {
		name, value, mode, want string
		valid                   bool
	}{
		{"default", "", "team", "127.0.0.1:8080", true},
		{"host development", "", "development", "127.0.0.1:8080", true},
		{"explicit host", "127.0.0.1:8080", "team", "127.0.0.1:8080", true},
		{"container team", "0.0.0.0:8080", "team", "0.0.0.0:8080", true},
		{"container development", "0.0.0.0:8080", "development", "", false},
		{"container missing auth", "0.0.0.0:8080", "", "", false},
		{"container unknown auth", "0.0.0.0:8080", "other", "", false},
		{"implicit wildcard", ":8080", "team", "", false},
		{"ipv6 wildcard", "[::]:8080", "team", "", false},
		{"hostname", "localhost:8080", "team", "", false},
		{"different port", "0.0.0.0:80", "team", "", false},
		{"external address", "192.0.2.1:8080", "team", "", false},
		{"whitespace", " 0.0.0.0:8080", "team", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := listenAddress(tc.value, tc.mode)
			if (err == nil) != tc.valid || got != tc.want {
				t.Fatalf("address=%q err=%v", got, err)
			}
		})
	}
}

func TestRunRejectsUnsafeListenerBeforeDatabase(t *testing.T) {
	t.Setenv("API_LISTEN_ADDRESS", "0.0.0.0:8080")
	t.Setenv("API_AUTH_MODE", "development")
	t.Setenv("DATABASE_URL", "invalid fixture connection")
	if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), "container API listener") {
		t.Fatalf("listener not rejected first: %v", err)
	}
}
