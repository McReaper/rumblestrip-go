package proof_test

import (
	"os/exec"
	"strings"
	"testing"
)

func guardRun(t *testing.T, dir string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t, "rumblestrip"), "guard", "--base", "base")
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

// WHY: a guard that fails locally on a changed test pushed an agent to
// bend the code to fit a wrong test (crash test r2-envtest). A protected
// change fails neither the guard nor CI's Guard gate: it is reported for
// the owner, whose approval status holds the merge. A bypass fails both.
func TestGuardLeavesProtectedChangesToTheOwnerAndFailsOnBypasses(t *testing.T) {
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
