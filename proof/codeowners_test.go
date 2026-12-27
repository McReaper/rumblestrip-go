package proof_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

func TestTheAppCodeOwnersHoldTheHarnessAndLeaveTheSpecToTheCheck(t *testing.T) {
	parallel(t)
	var owned []string
	for l := range strings.Lines(initFiles(t)[".github/CODEOWNERS"]) {
		if p, ok := strings.CutSuffix(strings.TrimSpace(l), " @OWNER"); ok {
			owned = append(owned, p)
		}
	}
	var want []string
	for _, h := range guard.Harness() {
		if !strings.HasPrefix(h, "**/") {
			h = "/" + h
		}
		want = append(want, h)
	}
	if !slices.Contains(owned, "**/.gitattributes") || !slices.Equal(owned, want) {
		t.Errorf("CODEOWNERS owns %q, the guard's harness is %q", owned, want)
	}
}

// WHY: GitHub takes a file's owners from the last pattern that matches it,
// so the rereads, listed with no owner after the harness, need no one.
func TestTheAppCodeOwnersLeaveTheRereadsToTheAgent(t *testing.T) {
	parallel(t)
	lines := slices.Collect(strings.Lines(initFiles(t)[".github/CODEOWNERS"]))
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	harness := slices.Index(lines, "/.rumblestrip/ @OWNER")
	free := slices.Index(lines, "/"+staledocs.File)
	if harness < 0 || free < harness {
		t.Errorf("CODEOWNERS must list /%s with no owner after /.rumblestrip/:\n%s", staledocs.File, strings.Join(lines, "\n"))
	}
}
