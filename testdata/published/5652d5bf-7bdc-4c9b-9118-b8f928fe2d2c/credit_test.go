package credit
import "testing"
func TestDuplicateCredit(t *testing.T) {
	if got := Total([]string{"E1","E1"}); got != 100 {
		t.Fatalf("duplicate-credit invariant: got %d, want 100", got)
	}
	if got := Total([]string{"E1","E2"}); got != 200 {
		t.Fatalf("distinct-credit invariant: got %d, want 200", got)
	}
}
