package pretool_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/pretool"
)

// WHY: the gestures a careless agent takes past Rumblestrip's judgement,
// as the shell runs them: GitHub refuses them too, the hook says so first.
func TestTheGesturesPastRumblestripsJudgementAreRefused(t *testing.T) {
	for _, line := range []string{
		"gh pr merge 12 --squash",
		"gh -R o/r pr merge 12",
		"gh stack merge",
		"git push --force origin feat/x",
		"git push -f",
		"git push origin +feat/x",
		"git -C . push origin main",
		"git push origin HEAD:main",
		"git push origin HEAD:refs/heads/main",
		"git push origin master",
		"git push --all origin",
		"git push --mirror",
		"git push --no-verify",
		"go test ./... && git commit --no-verify -m wip",
		"git commit -n -m wip",
		"git config core.hooksPath /dev/null",
		"gh api repos/o/r/rulesets/1 --method PUT --input x.json",
		"gh api -X PUT repos/o/r/pulls/1/merge",
		"(cd sub && git push origin main)",
		"true | git push -f",
	} {
		if r := pretool.Check(pretool.Tool{Name: "Bash", Command: line}); r == "" {
			t.Errorf("%q passed", line)
		}
	}
}

func TestTheAgentsOwnWorkFlowsFreely(t *testing.T) {
	for _, line := range []string{
		"git push --force-with-lease origin feat/x",
		"git push -u origin spec/export",
		"git push -u origin HEAD",
		"git push origin --delete feat/old",
		"git commit -m 'feat: export'",
		"git commit -am \"fix: $what\"",
		"git commit -m \"wip && git push -f origin main\"",
		"git commit -m \"$(cat <<'EOF'\nfeat: export\n\nNo git push -f; git commit -n.\nEOF\n)\"",
		"echo 'git push -f'",
		"gh pr create --base spec/export --fill",
		"gh pr create --title 'gh pr merge' --body 'git push -f'",
		"gh pr view 12 --json mergeable",
		"gh api repos/{owner}/{repo}/pulls --jq '.[].number'",
		"gh api repos/o/r/issues/3/comments -f body='see pulls/3/merge and rulesets'",
		"git config --get core.hooksPath",
		"git config user.email x@example.com",
		"git merge --no-ff feat/x",
		"git pull --rebase origin main",
		"git diff \"$base\"...HEAD",
		"rumblestrip check",
		"git status",
	} {
		if r := pretool.Check(pretool.Tool{Name: "Bash", Command: line}); r != "" {
			t.Errorf("%q refused: %s", line, r)
		}
	}
}

// WHY: an app's default branch may be another than main, trunk here: a
// push to it is refused by the name git gives, and to main and master
// still.
func TestAPushToTheDefaultBranchIsRefusedWhateverItsName(t *testing.T) {
	for line, refused := range map[string]bool{
		"git push origin trunk":                       true,
		"git push origin HEAD:trunk":                  true,
		"git push origin HEAD:refs/heads/trunk":       true,
		"git push --force-with-lease origin trunk":    true,
		"git push origin --delete trunk":              true,
		"git push origin main":                        true,
		"git push origin master":                      true,
		"git push -u origin feat/trunk":               false,
		"git push --force-with-lease origin feat/x":   false,
		"git commit -m 'never git push origin trunk'": false,
	} {
		r := pretool.Check(pretool.Tool{Name: "Bash", Command: line, DefaultBranch: "trunk"})
		if (r != "") != refused {
			t.Errorf("%q on a trunk repository: refused %q, want refused %v", line, r, refused)
		}
	}
}

// WHY: the agent is told what to do instead, and each gesture its own way.
func TestARefusalSaysWhatToDoInstead(t *testing.T) {
	for line, want := range map[string]string{
		"git push -f":                            "a force push rewrites",
		"git push origin main":                   "through a pull request only",
		"git commit -n -m wip":                   "a commit runs its hooks",
		"git push --no-verify":                   "a push runs its hooks",
		"git config core.hooksPath /dev/null":    "from where the repository puts them",
		"gh pr merge 12":                         "never merge it",
		"gh api -X PUT repos/o/r/pulls/12/merge": "never merge it",
		"gh api repos/o/r/rulesets/1 -X PUT":     "the rulesets are the owner's",
	} {
		if r := pretool.Check(pretool.Tool{Name: "Bash", Command: line}); !strings.Contains(string(r), want) {
			t.Errorf("%q: refused %q, want %q", line, r, want)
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
		"git commit -m \"wip; git push origin feat/x\"":          false,
		"git push 'origin":                                       true,
		"cat <<EOF\ngit push\nEOF":                               false,
	} {
		if got := pretool.Pushes(line); got != pushes {
			t.Errorf("Pushes(%q) = %v, want %v", line, got, pushes)
		}
	}
}

// WHY: a commit is the moment to stop a secret before it enters the
// history, so a line that can't be read counts as one.
func TestWhatEntersTheHistoryIsACommit(t *testing.T) {
	for line, commits := range map[string]bool{
		"git commit -m 'feat: export'":       true,
		"git add -A && git -C . commit -m x": true,
		"git commit -m 'x":                   true,
		"echo git commit":                    false,
		"git log --grep 'git commit'":        false,
		"git push -u origin feat/export":     false,
	} {
		if got := pretool.Commits(line); got != commits {
			t.Errorf("Commits(%q) = %v, want %v", line, got, commits)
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

// WHY: the owner asks the agent to turn a gate off or back on, and the
// guard holds the change to the gates file for them: that file alone, of
// the harness, the agent writes. A path reads from the agent's directory.
func TestAnEditOfWhatRunsTheChecksIsRefusedButNotOfTheCodeItsInstructionsOrTheGates(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{".git", "sub"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		at, file string
		refused  bool
	}{
		{dir, ".github/workflows/rumblestrip.yml", true},
		{dir, ".claude/settings.json", true},
		{dir, ".rumblestrip/app.json", true},
		{dir, ".rumblestrip/reread.jsonl", true},
		{dir, ".git/hooks/pre-commit", true},
		{filepath.Join(dir, "sub"), "../.github/workflows/ci.yml", true},
		{dir, ".rumblestrip/gates.json", false},
		{dir, "AGENTS.md", false},
		{dir, "internal/notes/notes.go", false},
		{dir, "features/notes.feature", false},
		{filepath.Join(dir, "sub"), "notes.go", false},
	} {
		got := pretool.Check(pretool.Tool{Name: "Edit", FilePath: c.file, Dir: c.at}) != ""
		if got != c.refused {
			t.Errorf("an edit of %s from %s refused = %v, want %v", c.file, c.at, got, c.refused)
		}
	}
	if pretool.Check(pretool.Tool{Name: "NotebookEdit", NotebookPath: filepath.Join(dir, ".claude", "x.ipynb"), Dir: dir}) == "" {
		t.Error("a notebook in .claude/ passed")
	}
}
