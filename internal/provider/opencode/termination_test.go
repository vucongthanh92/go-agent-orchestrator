//go:build darwin || linux

package opencode

import "testing"

func TestOnlyZombies(t *testing.T) {
	for _, tc := range []struct {
		list    string
		stopped bool
	}{
		{"12 Z\n12 Z+\n13 S", true},
		{"12 Z\n12 S", false},
		{"13 Z", false},
		{"12 Z\ninvalid", false},
		{"", false},
	} {
		if got := onlyZombies([]byte(tc.list), 12); got != tc.stopped {
			t.Errorf("process states %q: got %t, want %t", tc.list, got, tc.stopped)
		}
	}
}
