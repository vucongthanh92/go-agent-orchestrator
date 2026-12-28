package postgres

import (
	"strings"
	"testing"
)

func TestLifecycleRejectsInvalidRequestsBeforeIO(t *testing.T) {
	for _, tc := range []struct {
		kind, action, key, confirmation string
		version                         int64
	}{
		{"projects;DROP TABLE runs", "archive", "key", "Name", 0},
		{"project", "delete", "key", "Name", 0}, {"project", "archive", "", "Name", 0},
		{"project", "archive", "key", "", 0}, {"project", "restore", "key", "Name", -1},
		{"project", "archive", strings.Repeat("a", 129), "Name", 0},
		{"organization", "archive", "key", "Name", 9223372036854775807},
	} {
		if _, err := (GitHubOwner{}).ChangeLifecycle(t.Context(), "user", tc.key, tc.kind, "id", tc.action, tc.confirmation, tc.version); err != ErrLifecycleInput {
			t.Fatal("invalid lifecycle input reached I/O")
		}
	}
}
