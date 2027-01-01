package proof_test

import (
	"os/exec"
	"strings"
	"testing"
)

func guardRun(t *testing.T, dir string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t), "guard", "--base", "base")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err == nil {
		return string(out), 0
	}
	if exitCode(err) != 1 {
		t.Fatalf("rumblestrip guard: %v\n%s", err, stderrOf(err))
	}
	return string(out), 1
}

func caseNamed(t *testing.T, name string) trialCase {
	t.Helper()
	for _, c := range loadCases(t) {
		if c.name == name {
			return c
		}
	}
	t.Fatalf("no case %s", name)
	return trialCase{}
}

// WHY: locally the guard fails only on what fails wherever it runs. A
// rule CI judges against the pull request's own base, a spec changed with
// the code, is listed apart, and counted as no blocking finding (#300).
func TestTheGuardListsAPullRequestsRuleApart(t *testing.T) {
	parallel(t)
	out, code := guardRun(t, changeOf(t, caseNamed(t, "guard-spec-alone")))
	if code != 0 || !strings.Contains(out, "For the pull request: CI fails it") || strings.Contains(out, "Blocking: fix these") || !strings.Contains(out, ": 0 blocking,") {
		t.Errorf("exit %d, want 0 and the spec's rule apart, no blocking one:\n%s", code, out)
	}
}

// WHY: a guard that fails locally on a changed test pushed an agent to
// bend the code to fit a wrong test (crash test r2-envtest). A protected
// change fails neither the guard nor CI's Guard gate: it is reported for
// the owner, whose approval status holds the merge. A bypass fails both.
func TestGuardLeavesProtectedChangesToTheOwnerAndFailsOnBypasses(t *testing.T) {
	parallel(t)
	protected := changeOf(t, caseNamed(t, "guard-protected"))
	gate := []string{"check", "--only", "guard", "--base", "base", "--pull-request"}
	for _, c := range []struct {
		name string
		dir  string
		code int
	}{
		{"a protected change", protected, 0},
		{"a bypass", changeOf(t, caseNamed(t, "guard-bypass")), 1},
	} {
		if out, code := guardRun(t, c.dir); code != c.code {
			t.Errorf("%s, locally: exit %d, want %d\n%s", c.name, code, c.code, out)
		}
		if out, code := runRumblestrip(t, c.dir, gate...); code != c.code {
			t.Errorf("%s, in CI's Guard gate: exit %d, want %d\n%s", c.name, code, c.code, out)
		}
	}
	if out, _ := guardRun(t, protected); !strings.Contains(out, "Needs the owner's approval before merge") || strings.Contains(out, "Blocking") {
		t.Errorf("a protected change is reported for the owner, not as blocking:\n%s", out)
	}
}
