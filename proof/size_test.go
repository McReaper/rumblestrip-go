package proof_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// WHY: CI runs the Guard gate against the pull request's own base.
func pullRequestGuard(t *testing.T, dir string) (string, int) {
	t.Helper()
	return runRumblestrip(t, dir, "check", "--only", "guard", "--base", "base", "--pull-request")
}

// WHY: the owner reads the spec, not the code (ADR 9), so their approval
// of a change over the size would read nothing: the size is never theirs,
// and the agent splits the change into a stack. Only CI knows a pull
// request's own base: locally, a branch holds the branches below it in
// its stack, so its commits and its check go on.
func TestAPullRequestOverTheSizeFailsApprovedOrNotAndIsSplitInAStack(t *testing.T) {
	parallel(t)
	big := changeOf(t, caseNamed(t, "guard-size"))
	if out, code := guardRun(t, big); code != 0 || !strings.Contains(out, "Blocking: fix these") || strings.Contains(out, "Needs the owner's approval") {
		t.Errorf("locally, the size is the agent's, not the owner's: exit %d\n%s", code, out)
	}
	out, code := pullRequestGuard(t, big)
	if code != 1 || !strings.Contains(out, "FAIL guard\n") || !strings.Contains(out, ":0: size-lines: T3: this change touches 408 production lines, the limit is 400: split it") {
		t.Errorf("a pull request: exit %d\n%s", code, out)
	}
	if out, code := runRumblestrip(t, big, "check", "--only", "guard", "--base", "base"); code != 0 || !strings.Contains(out, "ok   guard\n") {
		t.Errorf("a branch, locally: exit %d\n%s", code, out)
	}
	gitIn(t, big, "update-ref", "refs/remotes/origin/main", "base")
	if out, code := hookRun(t, bash(t, big, "git commit --allow-empty -m more"), "pre-tool"); code != 0 {
		t.Errorf("a commit on the branch: exit %d\n%s", code, out)
	}
}

// WHY: Rumblestrip is laid out by command, not by module, and its cases
// and template are apps it judges: its own size is its own code's lines,
// in no module. The base's go.mod names it. The renamed trial builds no
// more, so its powers are the owner's to read: a note, which fails nothing.
func TestRumblestripCountsItsOwnLinesInNoModule(t *testing.T) {
	parallel(t)
	dir := changeOf(t, trialCase{name: "rumblestrip", uncommitted: true})
	commitTree(t, dir, map[string]string{"go.mod": withModule(t, dir, "github.com/McReaper/rumblestrip-go")})
	gitIn(t, dir, "branch", "-f", "base")
	commitTree(t, dir, map[string]string{
		"internal/guard/size.go":                 goFile("guard", 200),
		"internal/check/check.go":                goFile("check", 200),
		"proof/cases/big/internal/notes/big.go":  goFile("notes", 500),
		"template/internal/notes/notes_extra.go": goFile("notes", 10),
	})
	if out, code := pullRequestGuard(t, dir); code != 0 {
		t.Errorf("400 lines of its own, a case and the template: exit %d\n%s", code, out)
	}
	commitTree(t, dir, map[string]string{"internal/check/more.go": goFile("check", 1)})
	if out, code := pullRequestGuard(t, dir); code != 1 || !strings.Contains(out, ":0: size-lines: T3: this change touches 401 production lines") {
		t.Errorf("401 lines of its own: exit %d\n%s", code, out)
	}
}

// WHY: the guard reads the module's path as the base has it. An app that
// renames itself Rumblestrip and hides its code in template/ is judged as
// an app, and the rename is the owner's.
func TestAnAppRenamedRumblestripIsStillJudgedAsAnApp(t *testing.T) {
	parallel(t)
	dir := changeOf(t, trialCase{name: "spoof", uncommitted: true})
	commitTree(t, dir, map[string]string{
		"go.mod":                         withModule(t, dir, "github.com/McReaper/rumblestrip-go"),
		"template/internal/notes/big.go": goFile("notes", 900),
	})
	out, code := pullRequestGuard(t, dir)
	if code != 1 || !strings.Contains(out, ":0: size-lines: T3: this change touches 900 production lines") {
		t.Errorf("the pull request: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "go.mod:0: protected-gomod: T2: the module line moves to github.com/McReaper/rumblestrip-go, Rumblestrip's own path, and approving it lifts the size limit") {
		t.Errorf("the rename isn't the owner's:\n%s", out)
	}
}

func goFile(pkg string, lines int) string {
	return "package " + pkg + "\n" + strings.Repeat("// x\n", lines-1)
}

func withModule(t *testing.T, dir, module string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`(?m)^module .*$`).ReplaceAllString(string(data), "module "+module)
}

func commitTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, filepath.FromSlash(name))), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	commitFile(t, dir, files)
}
