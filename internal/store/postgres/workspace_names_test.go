package postgres

import (
	"strings"
	"testing"
)

func TestWorkspaceNameValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		valid bool
	}{
		{"Studio", true}, {"Dự án cá nhân", true}, {strings.Repeat("a", 120), true},
		{"", false}, {"  ", false}, {" padded ", false}, {"line\nbreak", false}, {"with\ttab", false}, {"control\u0085", false},
		{strings.Repeat("a", 121), false}, {strings.Repeat("界", 41), false}, {string([]byte{0xff}), false},
	} {
		if got := validWorkspaceName(tc.name); got != tc.valid {
			t.Errorf("validWorkspaceName(%q)=%v", tc.name, got)
		}
	}
	for _, version := range []int64{-1, 9223372036854775807} {
		if _, err := (GitHubOwner{}).RenameWorkspace(t.Context(), "user", "key", "organization", "id", "Valid", version); err != ErrWorkspaceName {
			t.Fatal("invalid version not rejected before I/O")
		}
	}
}
