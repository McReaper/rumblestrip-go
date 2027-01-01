package proof_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

func runRumblestrip(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t), args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if exitCode(err) != 1 {
		t.Fatalf("rumblestrip %v: %v\n%s", args, err, out)
	}
	return string(out), 1
}

// WHY: crash tests ran a local check.sh that missed a gate CI ran; rumblestrip
// check is the one command for both, so it must run every gate it lists
// and fail on any of them.
func TestCheckRunsEveryGateAndFailsOnAny(t *testing.T) {
	withZizmor(t)
	out, code := runRumblestrip(t, changeOf(t, trialCase{name: "no change"}), "check", "--base", "base", "--race=false")
	if code != 0 || !strings.Contains(out, "rumblestrip check: every gate passes") {
		t.Fatalf("a normal change: exit %d\n%s", code, out)
	}
	gates := rscheck.Gates(rscheck.Options{})
	for _, g := range gates {
		if !strings.Contains(out, "ok   "+g.Name+"\n") {
			t.Errorf("gate %s did not run or did not pass:\n%s", g.Name, out)
		}
	}
	if ran := len(regexp.MustCompile(`(?m)^ok   `).FindAllString(out, -1)); ran != len(gates) {
		t.Errorf("rumblestrip check ran %d gates, and lists %d:\n%s", ran, len(gates), out)
	}
	out, code = runRumblestrip(t, changeOf(t, caseNamed(t, "m5-only-tests")), "check", "--base", "base", "--race=false")
	if code != 1 || !strings.Contains(out, "FAIL sweep\n") || !strings.Contains(out, "Oldest is reached by tests only") {
		t.Errorf("a method only tests reach: exit %d\n%s", code, out)
	}
}

// WHY: a go.work would have go build another module than the one go.mod
// makes, and go install, as people install the program, reads go.mod
// alone. This one lists no module: a gate that read it would find no code,
// so each finds its case's violation only if it reads none.
func TestTheGoGatesReadNoGoWork(t *testing.T) {
	dir := overlay(t, caseNamed(t, "m1-simplicity"), caseNamed(t, "m5-only-tests"), caseNamed(t, "m5-deadcode"), caseNamed(t, "m11-nil"))
	if err := os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := runRumblestrip(t, dir, "check", "--only", "golangci-lint,rumblestrip-vet,sweep,deadcode,nilaway")
	for _, want := range []string{
		"m1case/m1.go:3:1: cognitive complexity 11",
		"m1case/m1.go:29: nesting: M1: control flow nested 3 deep",
		"infra/oldest.go:9: only-tests:",
		"list/unreached.go:3:6: unreachable func: Oldest",
		"nilcase/first.go:15:9: Potential nil panic",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the go gates beside a go.work lack %q", want)
		}
	}
	if t.Failed() {
		t.Log(out)
	}
}

// WHY: every gate runs unless the repository's owner turns it off, in a
// file of the harness, saying why (ADR 11). The check names it off and
// why, so it never reads as passed; a gate the file names must exist.
func TestCheckSkipsTheGatesTheOwnerTurnedOff(t *testing.T) {
	parallel(t)
	dir := overlay(t, caseNamed(t, "e1-boundaries"))
	if _, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint"); code != 1 {
		t.Fatalf("the layout's violations: exit %d, want 1", code)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".rumblestrip"), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(dir, ".rumblestrip", "gates.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"off": {"go-arch-lint": "laid out by command, not by module"}}`)
	out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint")
	if code != 0 || !strings.Contains(out, "off  go-arch-lint: turned off by the owner: laid out by command, not by module\n") {
		t.Errorf("a gate turned off: exit %d\n%s", code, out)
	}
	write(`{"off": {"archtest": "gone"}}`)
	if out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint"); code == 0 || !strings.Contains(out, `turns off "archtest", which is no gate`) {
		t.Errorf("a gate that doesn't exist: exit %d\n%s", code, out)
	}
	write(`{"off": {"go-arch-lint": " "}}`)
	if out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint"); code == 0 || !strings.Contains(out, "turns off go-arch-lint without saying why") {
		t.Errorf("a gate turned off without a reason: exit %d\n%s", code, out)
	}
}

// WHY: CI lists a pull request's jobs from its base's gates file, and each
// job reads that file too: a change that turns a gate off takes effect once
// merged, and can't skip the gate that would fail it. Locally, the tree's
// file decides.
func TestAPullRequestCantTurnOffItsOwnGate(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "e1-boundaries"))
	commitFile(t, dir, map[string]string{".rumblestrip/gates.json": `{"off": {"go-arch-lint": "laid out by command, not by module"}}`})
	pr := []string{"check", "--only", "go-arch-lint", "--base", "base", "--pull-request"}
	if out, code := runRumblestrip(t, dir, pr...); code != 1 || strings.Contains(out, "turned off by the owner") {
		t.Errorf("a pull request that turns its own gate off: exit %d, want 1\n%s", code, out)
	}
	if out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint", "--base", "base"); code != 0 || !strings.Contains(out, "turned off by the owner") {
		t.Errorf("the same change, checked locally: exit %d, want 0 and the gate off\n%s", code, out)
	}
	gitIn(t, dir, "branch", "-f", "base", "HEAD")
	if out, code := runRumblestrip(t, dir, pr...); code != 0 || !strings.Contains(out, "turned off by the owner") {
		t.Errorf("a pull request once the change merged: exit %d, want 0 and the gate off\n%s", code, out)
	}
}

// WHY: a pull request answers for the lines it changes (ADR 15). What the
// base already had, on a line the change leaves, fails nothing there, the
// rest of its file included; a line it modifies answers for its findings.
// Locally, the whole code is judged, as each night.
func TestAPullRequestAnswersForTheLinesItChanges(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "e1-boundaries"))
	gitIn(t, dir, "branch", "-f", "base", "HEAD")
	compare := "internal/notes/internal/domain/compare.go"
	old := readFile(t, filepath.Join(dir, compare))
	commitFile(t, dir, map[string]string{compare: strings.Replace(old, "cmp.Equal(a, b)", "cmp.Equal(b, a)", 1)})
	pr := []string{"check", "--only", "go-arch-lint", "--base", "base", "--pull-request"}
	if out, code := runRumblestrip(t, dir, pr...); code != 0 {
		t.Errorf("a pull request that leaves the base's findings' lines: exit %d, want 0\n%s", code, out)
	}
	if out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint", "--base", "base"); code != 1 || strings.Count(out, ": E") != 6 {
		t.Errorf("the same change, checked locally: exit %d, want 1 and the base's six findings\n%s", code, out)
	}
	commitFile(t, dir, map[string]string{compare: strings.Replace(old, `import "github.com/google/go-cmp/cmp"`, `import cmp "github.com/google/go-cmp/cmp"`, 1)})
	if out, code := runRumblestrip(t, dir, pr...); code != 1 || strings.Count(out, ": E") != 1 || !strings.Contains(out, compare+":3") {
		t.Errorf("a pull request that modifies a finding's line: exit %d, want 1 and that finding alone\n%s", code, out)
	}
}

// WHY: a pull request's own gates file takes effect once merged, so the
// guard checks it now: a gate it can't name, a reason it lacks or broken
// JSON fails it. What the base's file holds that this Rumblestrip can't
// read is skipped with a note, and the gate runs: a typo that merged, or a
// gate renamed since, never blocks the pull request that fixes it.
func TestAPullRequestsGatesFileIsCheckedAndTheBasesNeverBlocks(t *testing.T) {
	parallel(t)
	dir := changeOf(t, trialCase{name: "no change"})
	guard := []string{"check", "--only", "guard", "--base", "base", "--pull-request"}
	for file, want := range map[string]string{
		`{"off": {"gitleeks": "a typo"}}`: `turns off "gitleeks", which is no gate`,
		`{"off": {"go-arch-lint": " "}}`:  "turns off go-arch-lint without saying why",
		`{"off": {`:                       "unexpected end of JSON input",
	} {
		commitFile(t, dir, map[string]string{".rumblestrip/gates.json": file})
		if out, code := runRumblestrip(t, dir, guard...); code != 1 || !strings.Contains(out, ".rumblestrip/gates.json:0: gates: ") || !strings.Contains(out, want) {
			t.Errorf("a pull request whose gates file is %s: exit %d, want 1 and %q\n%s", file, code, want, out)
		}
	}
	commitFile(t, dir, map[string]string{".rumblestrip/gates.json": `{"off": {"gitleeks": "a typo", "go-arch-lint": "laid out by command"}}`})
	gitIn(t, dir, "branch", "-f", "base", "HEAD")
	commitFile(t, dir, map[string]string{".rumblestrip/gates.json": `{"off": {"go-arch-lint": "laid out by command"}}`})
	out, code := runRumblestrip(t, dir, "check", "--only", "guard,go-arch-lint", "--base", "base", "--pull-request")
	if code != 0 || !strings.Contains(out, "off  go-arch-lint: turned off by the owner: laid out by command\n") ||
		!strings.Contains(out, `note: the base's .rumblestrip/gates.json turns off "gitleeks", which is no gate`) {
		t.Errorf("the pull request that fixes a typo the base holds: exit %d, want 0, the gate off and a note\n%s", code, out)
	}
}
