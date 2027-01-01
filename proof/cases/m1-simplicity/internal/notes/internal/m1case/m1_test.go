package m1case_test

import "testing"

func sum(t *testing.T, a, b, c int) int {
	t.Helper()
	return a + b + c
}

func TestSum(t *testing.T) {
	t.Parallel()
	if sum(t, 1, 2, 3) != 6 {
		t.Error("sum")
	}
}
