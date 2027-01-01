//go:build darwin || linux

package runner

import (
	"testing"

	"github.com/vucongthanh92/go-agent-orchestrator/internal/agentruntime"
)

func TestScopedChanges(t *testing.T) {
	input := map[string][]byte{"a.go": []byte("a"), "b.go": []byte("b"), "go.mod": []byte("m")}
	changes, err := scopedChanges(input, map[string][]byte{"a.go": []byte("changed"), "c.go": []byte("new"), "go.mod": []byte("m")}, []string{"a.go", "b.go", "c.go"})
	if err != nil || len(changes) != 3 || changes[0].Path != "a.go" || !changes[1].Deleted || changes[1].Path != "b.go" || changes[2].Path != "c.go" {
		t.Fatalf("unexpected changes: %+v %v", changes, err)
	}
	for name, output := range map[string]map[string][]byte{
		"new file":     {"a.go": []byte("a"), "b.go": []byte("b"), "go.mod": []byte("m"), "extra": nil},
		"deleted file": {"a.go": []byte("a"), "b.go": []byte("b")},
	} {
		if _, err := scopedChanges(input, output, []string{"a.go"}); agentruntime.CodeOf(err) != agentruntime.CandidateRejected {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
}
