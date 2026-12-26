package op_test

import (
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/template/internal/platform/op"
)

func TestALimitIsTheDefaultOrOneGivenWithinTheRange(t *testing.T) {
	cases := []struct {
		given *op.Limit
		want  int
	}{
		{nil, 20},
		{new(op.Limit(1)), 1},
		{new(op.Limit(100)), 100},
	}
	for _, c := range cases {
		if got, err := c.given.Within(20, 100); err != nil || got != c.want {
			t.Errorf("Within(%v) = %d, %v; want %d", c.given, got, err, c.want)
		}
	}
	for _, n := range []op.Limit{0, -1, 101} {
		if _, err := new(n).Within(20, 100); err == nil || !strings.Contains(err.Error(), "give 1 to 100") {
			t.Errorf("Within(%d): err = %v, want the range named", n, err)
		}
	}
}
