package ghapp_test

import (
	"slices"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// WHY: rumblestrip app exec runs what its caller types, gh run watch or a
// big push say, on the caller's streams. No tool's deadline stops it: the
// caller does.
func TestTheAppsCommandHasNoDeadline(t *testing.T) {
	c := ghapp.Command([]string{"gh", "run", "watch"}, ghapp.Bot{Token: ghapp.Token{Value: "ghs_x"}, Identity: ghapp.Identity{Login: "app[bot]", ID: 7}})
	d, bounds := c.Limit()
	if token := slices.Contains(c.Env, "GH_TOKEN=ghs_x"); bounds || !token {
		t.Errorf("Command = deadline %s (%v), the App's token %v; want no deadline and the token", d, bounds, token)
	}
}
