package proof_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const guardTool = "guard/"

// WHY: the gates judge a change, as in an app's CI: the cases become a
// commit on top of the clean trial, the way a pull request sits on main.
func changeOf(t *testing.T, cases ...trialCase) string {
	t.Helper()
	dir := overlay(t)
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "clean trial")
	gitIn(t, dir, "branch", "base")
	for _, c := range cases {
		apply(t, c, dir)
	}
	if !slices.ContainsFunc(cases, func(c trialCase) bool { return c.uncommitted }) {
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "the change")
	}
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{
		"-c", "user.name=proof", "-c", "user.email=proof@example.com",
		"-c", "core.autocrlf=false", "-c", "commit.gpgsign=false",
	}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGuardReportsEveryCase(t *testing.T) {
	for _, c := range loadCases(t) {
		if !c.uses(guardTool) {
			continue
		}
		if !c.isolated {
			t.Errorf("case %s: a guard case is one change: mark it !isolated", c.name)
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			check(t, wantsOf(guardTool, c), findingsOf(t, guardTool, changeOf(t, c)))
		})
	}
}

// WHY: no flag makes shellcheck ignore its disable directive, in a script
// of any name, nor PSScriptAnalyzer its attribute, written in any case.
// gitleaks and zizmor run told to ignore their comments, and a Go function
// may be named like the attribute: none of those is refused. Rumblestrip's
// own guard reads its cases' lines, so the files are written here, each
// refused marker cut in two.
func TestGuardRefusesTheSuppressionsNoFlagTurnsOff(t *testing.T) {
	dir := changeOf(t, trialCase{name: "suppressions", uncommitted: true})
	commitFile(t, dir, map[string]string{
		"check.sh": "#!/bin/sh\n# shell" + "check source=lib.sh disable=SC1091\n. ./lib.sh\n",
		"install.ps1": "[Diagnostics.CodeAnalysis.Suppress" + "MessageAttribute('PSAvoidUsingWriteHost', '')]\n" +
			"[diagnostics.codeanalysis.suppress" + "message('PSAvoidUsingCmdletAliases', '')]\nparam()\n",
		"ci.yml":   "steps:\n  - run: make # zizmor: ignore[template-injection]\n",
		"notes.md": "The demo key <!-- gitleaks:allow -->\n",
		"internal/notes/internal/add/key_test.go": "package add_test\n\nconst key = \"demo\" // gitleaks:allow\n\n" +
			"func SuppressMessage(id string) error { return nil }\n",
	})
	silenced := " T2: a finding is fixed, not silenced"
	var wants []want
	for i, l := range []string{
		"guard/bypass-suppression check.sh:2" + silenced,
		"guard/bypass-suppression install.ps1:1" + silenced,
		"guard/bypass-suppression install.ps1:2" + silenced,
	} {
		wants = append(wants, parseWant(t, wantLine{"suppressions", i + 1, l}))
	}
	check(t, wants, findingsOf(t, guardTool, dir))
}

// WHY: the owner reads a pull request that changes the spec, so code
// beside it would merge unread. Only CI knows a pull request's own base:
// locally, a build branch holds the spec branch below it in its stack, so
// the check judges a pull request only when told its base is one.
func TestCheckRefusesAPullRequestThatChangesTheSpecAndTheCode(t *testing.T) {
	parallel(t)
	mixed := changeOf(t, caseNamed(t, "guard-spec-alone"))
	if out, code := runRumblestrip(t, mixed, "check", "--only", "guard", "--base", "base"); code != 0 || !strings.Contains(out, "ok   guard\n") {
		t.Errorf("a branch, locally: exit %d\n%s", code, out)
	}
	out, code := runRumblestrip(t, mixed, "check", "--only", "guard", "--base", "base", "--pull-request")
	if code != 1 || !strings.Contains(out, "FAIL guard\n") || !strings.Contains(out, "internal/notes/internal/add/add.go:0: spec-alone: T3: the spec changes") {
		t.Errorf("a pull request that changes the spec and the code: exit %d\n%s", code, out)
	}
	spec := changeOf(t, caseNamed(t, "guard-spec"))
	if out, code := runRumblestrip(t, spec, "check", "--only", "guard", "--base", "base", "--pull-request"); code != 0 {
		t.Errorf("a pull request that changes only the spec: exit %d\n%s", code, out)
	}
}
