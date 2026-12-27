package plural_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/plural"
)

func TestCountNamesOneThingOrMany(t *testing.T) {
	for _, c := range []struct {
		n         int
		one, want string
		many      []string
	}{
		{0, "problem", "0 problems", nil},
		{1, "problem", "1 problem", nil},
		{2, "problem", "2 problems", nil},
		{1, "change is", "1 change is", []string{"changes are"}},
		{3, "change is", "3 changes are", []string{"changes are"}},
	} {
		if got := plural.Count(c.n, c.one, c.many...); got != c.want {
			t.Errorf("Count(%d, %q, %q) = %q, want %q", c.n, c.one, c.many, got, c.want)
		}
	}
}
