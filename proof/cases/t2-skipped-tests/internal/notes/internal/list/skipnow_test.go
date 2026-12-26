package list_test

import "testing"

func TestSoon(t *testing.T) {
	t.Skipf("soon: %d", 1)
}

func TestNever(t *testing.T) {
	t.SkipNow()
}
