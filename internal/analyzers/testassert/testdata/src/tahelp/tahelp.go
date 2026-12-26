package tahelp

import "testing"

// Equal is another package's helper: its body isn't visible to the test's
// package, so passing it the T counts as a check.
func Equal(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}
