package proof_test

import (
	"strings"
	"testing"
)

// WHY: CI runs the Guard gate against the pull request's own base.
func pullRequestGuard(t *testing.T, dir string) (string, int) {
	t.Helper()
	return runRumblestrip(t, dir, "check", "--only", "guard", "--base", "base", "--pull-request")
}

// WHY: a big pull request gets a note asking the agent to split it, and
// fails nothing. Only CI knows a pull request's own base: locally, a
// branch holds the branches below it in its stack, so it gets none.
func TestAPullRequestOverTheSizeGetsANoteAskingToSplitIt(t *testing.T) {
	parallel(t)
	big := changeOf(t, caseNamed(t, "guard-size"))
	out, code := pullRequestGuard(t, big)
	if code != 0 || !strings.Contains(out, "ok   guard\n") || !strings.Contains(out, "note: :0: size-lines: T3: this change touches 408 production lines, the limit is 400: nothing fails, but split it") {
		t.Errorf("a pull request: exit %d\n%s", code, out)
	}
	if out, code := runRumblestrip(t, big, "check", "--only", "guard", "--base", "base"); code != 0 || strings.Contains(out, "size-lines") {
		t.Errorf("a branch, locally: exit %d\n%s", code, out)
	}
}
