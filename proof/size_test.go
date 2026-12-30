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

// WHY: Rumblestrip is laid out by command, not by module, and its cases
// and template are apps it judges: its own size is its own code's lines,
// in no module.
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
	if out, _ := pullRequestGuard(t, dir); strings.Contains(out, "size-") {
		t.Errorf("400 lines of its own, a case and the template:\n%s", out)
	}
	commitTree(t, dir, map[string]string{"internal/check/more.go": goFile("check", 1)})
	if out, _ := pullRequestGuard(t, dir); !strings.Contains(out, ":0: size-lines: T3: this change touches 401 production lines") || strings.Contains(out, "size-modules") {
		t.Errorf("401 lines of its own:\n%s", out)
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
