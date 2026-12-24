package opencode

import (
	"slices"
	"testing"
)

func TestRunArgs(t *testing.T) {
	prompt := "--auto\nReview the fixture"
	got, err := RunArgs("example/model#variant", prompt)
	want := []string{"run", "--standalone", "--archived", "--format", "json", "--model", "example/model#variant", "--", prompt}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("RunArgs = %q, %v; want %q", got, err, want)
	}
	for _, model := range []string{"", "model", "/model", "example/", "--auto/model", "example/a b"} {
		if _, err := RunArgs(model, "review"); err == nil {
			t.Errorf("accepted model %q", model)
		}
	}
	for _, prompt := range []string{" ", "review\x00"} {
		if _, err := RunArgs("example/model", prompt); err == nil {
			t.Errorf("accepted prompt %q", prompt)
		}
	}
}
