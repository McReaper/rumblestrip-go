package proof_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const guardTool = "guard/"

type guardRow struct {
	Rule    string `json:"rule"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// WHY: the guard reads a change, not a tree: each case becomes a commit on
// top of the clean trial, the way a pull request sits on main.
func changeOf(t *testing.T, c trialCase) string {
	t.Helper()
	dir := overlay(t)
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "clean trial")
	gitIn(t, dir, "branch", "base")
	apply(t, c, dir)
	if !c.uncommitted {
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", c.name)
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

func guardFindings(t *testing.T, dir string) []finding {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t, "rumblestrip"), "guard", "--base", "base", "--json")
	cmd.Dir = dir
	cmd.Env = os.Environ()
	out, err := cmd.Output()
	if err != nil && exitCode(err) != 1 {
		t.Fatalf("rumblestrip guard: %v\n%s", err, stderrOf(err))
	}
	var rows []guardRow
	if err := json.Unmarshal(out, &rows); err != nil {
		t.Fatalf("rumblestrip guard: %v\n%s", err, out)
	}
	findings := make([]finding, 0, len(rows))
	for _, r := range rows {
		findings = append(findings, finding{tool: guardTool + r.Rule, file: r.File, line: r.Line, text: r.Message})
	}
	return findings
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
			check(t, wantsOf(guardTool, c), guardFindings(t, changeOf(t, c)))
		})
	}
}

// WHY: apps target Linux and Windows, and the checks build for both on one
// architecture. Rumblestrip's own guard reads every Go file its changes
// add, its cases' too, so the files that break this rule are written here.
func TestGuardRefusesAFileNoCheckBuilds(t *testing.T) {
	dir, list := systemsChange(t), "internal/notes/internal/list/"
	neither := " T2: the file builds for neither Linux nor Windows, so no check reads it"
	var wants []want
	for i, l := range []string{
		"guard/bypass-system " + list + "sort_darwin.go:0 T2: the name's _darwin suffix builds the file for a system or an architecture no check builds for",
		"guard/bypass-system " + list + "sort_arm64.go:0 T2: the name's _arm64 suffix builds the file for a system or an architecture no check builds for",
		"guard/bypass-system " + list + "fast.go:1 T2: build tag arm64 names a system or an architecture no check builds for",
		"guard/bypass-system " + list + "never.go:1" + neither,
		"guard/bypass-system " + list + "crossed_windows.go:1" + neither,
		"guard/bypass-system " + list + "plus.go:1" + neither,
		"guard/bypass-system " + list + "future.go:1" + neither,
		"guard/bypass-system " + list + "old.go:1" + neither,
		"guard/bypass-system " + list + "moved_windows.go:1" + neither,
	} {
		wants = append(wants, parseWant(t, wantLine{"systems", i + 1, l}))
	}
	check(t, wants, guardFindings(t, dir))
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
	check(t, wants, guardFindings(t, dir))
}

// WHY: a file built for Linux sits in the base, and the change renames it
// for Windows without adding a line. Two +build lines both hold, and a Go
// version tag holds up to the module's go line.
func systemsChange(t *testing.T) string {
	t.Helper()
	dir := changeOf(t, trialCase{name: "systems", uncommitted: true})
	list := "internal/notes/internal/list/"
	commitFile(t, dir, map[string]string{list + "posix.go": "//go:build linux\n\npackage list\n\nconst posix = true\n"})
	gitIn(t, dir, "branch", "-f", "base")
	gitIn(t, dir, "mv", list+"posix.go", list+"moved_windows.go")
	commitFile(t, dir, map[string]string{
		list + "sort_darwin.go":     "package list\n",
		list + "sort_arm64.go":      "package list\n",
		list + "fast.go":            "//go:build linux && arm64\n\npackage list\n",
		list + "never.go":           "//go:build linux && windows\n\npackage list\n",
		list + "crossed_windows.go": "//go:build linux\n\npackage list\n",
		list + "plus.go":            "// +build linux\n// +build windows\n\npackage list\n",
		list + "future.go":          "//go:build go1.99 && linux\n\npackage list\n",
		list + "old.go":             "//go:build !go1.1\n\npackage list\n",
		list + "recent.go":          "//go:build go1.21\n\npackage list\n",
		list + "open_windows.go":    "package list\n",
		list + "open_other.go":      "//go:build !windows\n\npackage list\n",
	})
	return dir
}

// WHY: the owner reads a pull request that changes the spec, so code
// beside it would merge unread. Only CI knows a pull request's own base:
// locally, a build branch holds the spec branch below it in its stack, so
// the check judges a pull request only when told its base is one.
func TestCheckRefusesAPullRequestThatChangesTheSpecAndTheCode(t *testing.T) {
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
