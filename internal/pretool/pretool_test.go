package pretool_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/pretool"
)

func TestTheGesturesPastRumblestripsJudgementAreRefused(t *testing.T) {
	for _, line := range []string{
		"gh pr merge 12 --squash",
		"git push --force origin feat/x",
		"git push -f",
		"git push origin +feat/x",
		"git -C . push origin main",
		"git push origin HEAD:main",
		"git push --force-with-lease origin main",
		"go test ./... && git commit --no-verify -m wip",
		"git -c core.hooksPath=/dev/null commit -n -m wip",
		"gh api repos/o/r/rulesets/1 --method PUT --input x.json",
	} {
		if pretool.Check(pretool.Tool{Name: "Bash", Command: line}) == "" {
			t.Errorf("%q passes", line)
		}
	}
}

func TestTheAgentsOwnWorkFlowsFreely(t *testing.T) {
	for _, line := range []string{
		"git push --force-with-lease origin feat/x",
		"git push -u origin spec/export",
		"git commit -m 'feat: export'",
		"gh pr create --base spec/export --fill",
		"rumblestrip check",
		"git log --oneline main",
	} {
		if r := pretool.Check(pretool.Tool{Name: "Bash", Command: line}); r != "" {
			t.Errorf("%q refused: %s", line, r)
		}
	}
}

func TestWhatSendsTheWorkToGitHubIsAPush(t *testing.T) {
	for line, pushes := range map[string]bool{
		"git push -u origin feat/export":                         true,
		"go test ./... && git -C . push":                         true,
		"gh stack push":                                          true,
		"gh stack submit --auto":                                 true,
		"gh stack sync":                                          true,
		"gh pr create --base spec/export --fill":                 false,
		"gh stack link spec/export feat/export":                  true,
		"gh stack link 38 feat/export":                           true,
		"gh stack link 38 39":                                    false,
		"gh stack link --open https://github.com/o/r/pull/38 39": false,
		"gh stack view":                                          false,
		"git commit -m 'feat: export'":                           false,
		"echo git push":                                          false,
		"git log --oneline origin/main..feat/export":             false,
	} {
		if got := pretool.Pushes(line); got != pushes {
			t.Errorf("Pushes(%q) = %v, want %v", line, got, pushes)
		}
	}
}

func TestOnlyRumblestripSetupRunsBeforeSetup(t *testing.T) {
	for line, only := range map[string]bool{
		"rumblestrip setup":                       true,
		"rumblestrip setup 2>&1 | tail -50":       true,
		"rumblestrip setup | grep -v Pulling":     true,
		"/c/Users/dev/bin/rumblestrip setup":      true,
		"rumblestrip setup; git push origin main": false,
		"rumblestrip setup && go test ./...":      false,
		"rumblestrip setup & git push":            false,
		"rumblestrip setup | xargs git push":      false,
		"rumblestrip setup $(git push)":           false,
		"rumblestrip setup `git push`":            false,
		"rumblestrip setup || git push":           false,
		"git push; rumblestrip setup":             false,
		"rumblestrip check":                       false,
	} {
		if got := pretool.SetupOnly(line); got != only {
			t.Errorf("SetupOnly(%q) = %v, want %v", line, got, only)
		}
	}
}

func TestAnEditOfWhatRunsTheChecksIsRefusedButNotOfTheCodeOrItsInstructions(t *testing.T) {
	dir := repository(t)
	for file, refused := range map[string]bool{
		".github/workflows/rumblestrip.yml": true,
		".github/gates.json":                true,
		".claude/settings.json":             true,
		".rumblestrip/sync":                 true,
		".rumblestrip/app.json":             true,
		".rumblestrip/reread.jsonl":         true,
		".rumblestrip/gates.json.bak":       true,
		"AGENTS.md":                         false,
		"internal/notes/notes.go":           false,
		"features/notes.feature":            false,
	} {
		got := pretool.Check(pretool.Tool{Name: "Edit", FilePath: filepath.Join(dir, filepath.FromSlash(file)), Dir: dir}) != ""
		if got != refused {
			t.Errorf("an edit of %s refused = %v, want %v", file, got, refused)
		}
	}
}

// WHY: a repository with a subdirectory, sub, and links into the harness:
// gh to .github, wf to .github/workflows, notes.md to a workflow, and two
// that lead nowhere, one to a missing file, one to itself.
func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{".git", "sub", ".github/workflows"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".github", "workflows", "ci.yml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"gh": ".github", "wf": filepath.Join(".github", "workflows"), "notes.md": filepath.Join(".github", "workflows", "ci.yml"), "gone": "missing.yml", "loop": "loop"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// WHY: the system takes an edit's path from the agent's directory, through
// ".." and symlinks, in any case on Windows and macOS: the hook reads it as
// the system will, from the repository's root, wherever the agent works, and
// refuses a path it can't resolve.
func TestAnEditIsJudgedWhereItWritesNotWhereItsPathPoints(t *testing.T) {
	dir := repository(t)
	sub := filepath.Join(dir, "sub")
	for _, c := range []struct {
		dir, file string
		refused   bool
	}{
		{dir, "./.github/x", true},
		{dir, "sub/../.github/x", true},
		{dir, "./.claude/settings.json", true},
		{dir, "./.rumblestrip/new", true},
		{dir, "gh/x", true},
		{dir, "wf/../x", true},
		{dir, "notes.md", true},
		{dir, ".GitHub/x", true},
		{dir, "gone", true},
		{dir, "loop", true},
		{dir, ".git/hooks/pre-commit", true},
		{sub, "../.GIT/config", true},
		{sub, filepath.Join(dir, ".github", "x"), true},
		{sub, "../.github/x", true},
		{sub, "../.rumblestrip/app.json", true},
		{dir, ".gıthub/x", true},
		{sub, "../notes.go", false},
		{dir, "new/../notes.go", false},
		{sub, filepath.Join(sub, ".github", "x"), false},
		{sub, ".github/x", false},
		{dir, "sub/.github/x", false},
		{dir, filepath.Join(t.TempDir(), ".github", "x"), false},
	} {
		got := pretool.Check(pretool.Tool{Name: "Write", FilePath: c.file, Dir: c.dir})
		if (got != "") != c.refused {
			t.Errorf("an edit of %s from %s: refused %q, want refused %v", c.file, c.dir, got, c.refused)
		}
	}
}

// WHY: NotebookEdit names the notebook it writes in notebook_path.
func TestANotebookEditIsJudgedByItsNotebook(t *testing.T) {
	dir := repository(t)
	if r := pretool.Check(pretool.Tool{Name: "NotebookEdit", NotebookPath: ".github/x.ipynb", Dir: dir}); r == "" {
		t.Error("a notebook in .github/ passes")
	}
	if r := pretool.Check(pretool.Tool{Name: "NotebookEdit", NotebookPath: "notes.ipynb", Dir: dir}); r != "" {
		t.Errorf("a notebook in the code is refused: %s", r)
	}
}
