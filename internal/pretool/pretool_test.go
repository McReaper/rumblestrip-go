package pretool_test

import (
	"os"
	"path/filepath"
	"strings"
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
		"git commit -nm wip",
		"git commit --no-verif -m wip",
		"git push origin HEAD:refs/heads/main",
		"git push origin refs/heads/master",
		"git push origin --delete main",
		"git push --mirror",
		"git push --all origin",
		"git push -fu origin feat/x",
		"git push 'origin' \"+feat/x\"",
		`\git push origin ma\in`,
		"git -C dir push -f",
		"git --git-dir .git push origin main",
		"env git push -f",
		"env -u HOME git push -f",
		"command git push --force",
		"exec /usr/bin/git push -f",
		`'C:\Program Files\Git\cmd\git.exe' push -f`,
		"sh -c 'git push -f'",
		"bash -lc \"git commit --no-verify -m wip\"",
		"eval 'git push' -f",
		"(cd sub && git push origin main)",
		"true | git push -f",
		"echo \"$(git push -f)\"",
		"git push 'origin",
		"git commit -an -m wip",
		"git commit -m wip -n",
		"git commit -m -- -n",
		"git commit -F msg.txt -n",
		"git push -o ci.skip -f origin feat/x",
		"git push --no-verify",
		"git push --no-verif origin feat/x",
		"git -c core.HooksPath=/dev/null commit -m wip",
		"git --config-env=core.hooksPath=HOOKS commit -m wip",
		"git --config-env core.hooksPath=HOOKS commit -m wip",
		"git -c include.path=/tmp/x commit -m wip",
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null git commit -m wip",
		"export GIT_CONFIG_PARAMETERS=\"'core.hookspath'='/dev/null'\"; git commit -m wip",
		"env GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0= git commit -m wip",
		"git config core.hooksPath /dev/null",
		"git -c alias.p='push --force' p",
		"git -c alias.ci=commit ci -m wip",
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.p GIT_CONFIG_VALUE_0='push -f' git p",
		"env GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0= ./x.sh",
		"git config --global alias.p 'push -f'",
		"git config set alias.p 'push -f'",
		"bash <<EOF\ngit push -f\nEOF",
		"sh -s <<'EOF'\ngit commit -nm wip\nEOF",
		"bash <<<'git push -f'",
		"env bash <<EOF\ngit push origin main\nEOF",
		"bash -c 'echo \"$1\"; git push -f' _ \"it's\"",
		"bash -c -o pipefail 'git push -f'",
		"timeout -s KILL 5 git push -f",
		"sudo -u bob git push -f",
		"alias p='git push -f'; p",
		"alias g=git\ng push -f",
		"git config --global alias.p 'push -f'; git p",
		"git -c remote.origin.push=+HEAD:main push",
		"git config remote.origin.mirror true",
		"GIT_CONFIG_PARAMETERS=\"'remote.origin.push'='+HEAD:main'\" git push",
		"GIT_CONFIG_GLOBAL=/tmp/cfg git push",
		"env GIT_CONFIG_SYSTEM=/tmp/cfg git commit -m wip",
		"export GIT_CONFIG_GLOBAL=/tmp/cfg",
		"gh pr -R o/r merge 12",
		"gh stack merge",
		"gh api -X PUT repos/o/r/pulls/12/merge",
		"gh api --method PUT /repos/{owner}/{repo}/pulls/12/merge",
		"gh api repos/o/r/merges -f base=main -f head=feat/x",
		"gh api graphql -f query='mutation { mergePullRequest(input: {pullRequestId: \"x\"}) { clientMutationId } }'",
		"gh api -X PATCH repos/o/r/git/refs/heads/main -f sha=abc -F force=true",
		"gh alias set m 'pr merge'",
		"gh repo sync --force",
		"gh repo sync o/r -b main --force",
		"hub push -f",
		"hub -C . push origin main",
		"hub api -X PUT repos/o/r/pulls/12/merge",
		"git merge --no-verify feat/x",
		"git merge --no-veri feat/x",
		"git pull --no-verify",
		"find . -exec git push -f \\;",
		"find . -name x -execdir sh -c 'git push -f' ';'",
		"find . -exec git push origin {} +",
		"ssh-agent git push -f",
		"ssh-agent -t 60 git push -f",
		"script -c 'git push -f'",
		"script -qc 'git push -f' /dev/null",
		"script --command='git push -f'",
		"script --comm 'git push -f'",
		"sh -c \"$(echo git push -f)\"",
		"bash -c \"$CMD\"",
		"eval \"$cmd\"",
		"$g push -f",
		"\"$GIT\" push -f",
		"$(which git) push -f",
		"git $sub -f",
		"git -$o push",
		"git -c \"$kv\" commit -m wip",
		"git config \"$key\" /dev/null",
		"git push $F",
		"git push origin \"$BRANCH\"",
		"git push -u origin \"$(git branch --show-current)\"",
		"git commit \"$F\" -m wip",
		"git merge \"$opt\" feat/x",
		"gh api \"repos/o/r/pulls/$N/merge\" -X PUT",
		"gh \"$cmd\" merge 12",
		"echo -f | xargs git push",
		"git push origin {main,feat/x}",
		"git push origin ma{in,}",
		"git push $'-\\x66'",
		"bash <<EOF\n$CMD\nEOF",
		"bash -lc \"cd $DIR && git push origin feat/x\"",
		"eval \"$(ssh-agent -s)\"",
		"git push origin -- \"$BRANCH\"",
		"git push origin heads/main",
		"gh api \"repos/o/r/pulls/$PR/comments\" -f body=x",
		"gh api -X\"$M\" repos/o/r/pulls",
		"gh api repos/o/r/rulesets",
		"gh api graphql -F query=@merge.graphql",
		"gh api graphql --input query.json",
		"gh api graphql -f query='mutation { createCommitOnBranch(input: {}) { commit { oid } } }'",
		"gh api -X PUT repos/o/r/contents/README.md -f message=x -f content=eA== -f branch=main",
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
		"git -C dir push --force-with-lease",
		"git commit -m \"wip && git push -f origin main\"",
		"git commit -mnope",
		"git commit -m \"$(cat <<'EOF'\nfeat: export\n\nNo git push -f; git commit -n.\nEOF\n)\"",
		"git push origin --delete feat/old",
		"git push -o ci.skip origin feat/x",
		"echo 'git push -f'",
		"git commit -m -n",
		"git commit --message -n",
		"git push -o -f origin feat/x",
		"git push --push-option -f origin feat/x",
		"git -c user.name=x commit -m wip",
		"git config user.email x@example.com",
		"git config --get core.hooksPath",
		"git config --unset core.hooksPath",
		"git config get alias.p",
		"git config --list",
		"git config user.name \"Alias. X\"",
		"cat <<EOF > notes.md\nNever git push -f: it's the owner's call.\nEOF",
		"bash -c 'echo \"$1\"' _ \"it's\"",
		"timeout 5 echo git push -f",
		"env -i HOME=/tmp echo git push -f",
		"git status",
		"git diff \"$base\"...HEAD",
		"git log --oneline \"$(git merge-base HEAD origin/main)\"..HEAD",
		"git add \"$f\" *.go",
		"git commit --message=\"$(cat msg.txt)\"",
		"git commit -am \"fix: $what\"",
		"git push -o \"$opt\" origin feat/x",
		"git -C \"$dir\" status",
		"git config user.name \"$NAME\"",
		"git merge --no-ff feat/x",
		"git pull --rebase origin main",
		"git branch --merged | xargs git branch -d",
		"find . -name '*.go' -exec gofmt -l {} +",
		"alias ll='ls -l'",
		"\"$(go env GOPATH)/bin/golangci-lint\" run ./...",
		"gh pr view 12 --json mergeable",
		"gh pr create --title 'gh pr merge' --body 'git push -f; alias p=git'",
		"gh api repos/{owner}/{repo}/pulls --jq '.[].number'",
		"gh repo sync",
		"git commit -m 'alias p=\"git push -f\"; gh api -X PUT repos/o/r/pulls/1/merge; $g push'",
		"ssh-agent -s",
		"git push origin HEAD:trunk",
		"git push -u origin HEAD",
		"gh pr create --title 'feat: export' --body \"$(cat <<'EOF'\n## Summary\nNo gh pr merge.\nEOF\n)\"",
		"gh api repos/o/r/issues/3/comments -f body='we should not automerge this'",
		"gh api repos/o/r/issues/3/comments -f body='see pulls/3/merge, git/refs and rulesets'",
		"gh api repos/o/r/issues/3/comments -f body=\"$(cat body.md)\"",
		"gh api graphql -f query='query { repository(owner: \"o\", name: \"r\") { pullRequest(number: 3) { autoMergeRequest { enabledAt } } } }'",
		"gh api repos/o/r/commits/$(git rev-parse HEAD)/check-runs --jq '.check_runs[].conclusion'",
		"gh api \"repos/o/r/pulls/$PR/comments\"",
		"gh api -X GET \"repos/o/r/pulls/$PR/comments\"",
		"gh api repos/o/r/pulls/3/merge",
		"gh browse \"$FILE\"",
		"git commit -m x -- \"$file\"",
		"git merge --no-ff -- \"$branch\"",
		"sh -c \"go test $PKG\"",
		"bash -lc \"cd $DIR && go test ./...\"",
		"bash <<EOF\ncd $DIR && make\nEOF",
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
		"git push origin HEAD:heads/trunk":            true,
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
		"alias p='git push -f'; p":                   "an alias hides",
		"$g push -f":                                 "built at run time",
		"git push origin \"$BRANCH\"":                "built at run time",
		"find . -exec git push -f \\;":               "a force push rewrites",
		"gh api -X PUT repos/o/r/pulls/12/merge":     "never merge it",
		"GIT_CONFIG_GLOBAL=/tmp/cfg git push":        "another config file",
		"git -c remote.origin.push=+HEAD:main push":  "push refspec",
		"git merge --no-verify feat/x":               "a merge runs its hooks",
		"gh repo sync --force":                       "a forced sync",
		"gh api -X PATCH repos/o/r/git/refs/heads/x": "push with git",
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
		"env git push":                                           true,
		"sh -c 'go test ./... && git push'":                      true,
		"git push 'origin":                                       true,
		"bash <<<'git push'":                                     true,
		"hub push -u origin feat/export":                         true,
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
		"sh -c 'git commit -m x'":            true,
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
// the harness, the agent writes.
func TestAnEditOfWhatRunsTheChecksIsRefusedButNotOfTheCodeItsInstructionsOrTheGates(t *testing.T) {
	dir := repository(t)
	for file, refused := range map[string]bool{
		".github/workflows/rumblestrip.yml": true,
		".github/gates.json":                true,
		".claude/settings.json":             true,
		".rumblestrip/sync":                 true,
		".rumblestrip/app.json":             true,
		".rumblestrip/reread.jsonl":         true,
		".rumblestrip/gates.json.bak":       true,
		".rumblestrip/gates.json":           false,
		".Rumblestrip/Gates.json":           false,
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
		{dir, "./.rumblestrip/gates.json", false},
		{sub, "../.rumblestrip/gates.json", false},
		{dir, "new/../.rumblestrip/gates.json", false},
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

// WHY: the image reads the host's paths as the host does: from its cwd,
// "." and ".." taken, the root in any case, a Windows name's trailing dots
// and spaces dropped, a Linux one's kept. What the image can't follow
// fails.
func TestTheHostsPathsAreReadAsTheHostReadsThem(t *testing.T) {
	linux := pretool.Host{Root: "/home/u/repo", Image: "/work"}
	windows := pretool.Host{Root: `C:\Users\u\repo`, Image: "/work"}
	for _, c := range []struct {
		host      pretool.Host
		cwd, path string
		want      string
	}{
		{linux, "/home/u/repo/sub", "../.github/x", "/work/.github/x"},
		{linux, "/home/u/repo", "/home/u//repo/./a/../.github/x", "/work/.github/x"},
		{linux, "/home/u/repo", "/home/u/other/x", "/home/u/other/x"},
		{linux, "/home/u/repo", "/home/u/repository/x", "/home/u/repository/x"},
		{linux, "/home/u/repo", "/home/u/repo/d./e /x", "/work/d./e /x"},
		{linux, "/home/u/repo", "/home/u/REPO/x", "/work/x"},
		{pretool.Host{Root: "/home/u/repo//", Image: "/work"}, "/home/u/repo", "x", "/work/x"},
		{pretool.Host{Root: `C:\Users\u\Iris`, Image: "/work"}, `C:\`, `C:\Users\u\ırıs\x`, "/work/x"},
		{windows, `C:\Users\u\repo\sub`, `..\.github \x`, "/work/.github/x"},
		{windows, `C:\Users\u\repo`, `\Users\U\Repo\x.go`, "/work/x.go"},
		{windows, `C:\Users\u\repo`, `/c/users/u/repo/x.go`, "/work/x.go"},
		{windows, `C:\Users\u\repo`, `D:\x\y`, "D:/x/y"},
	} {
		if got, err := c.host.Path(c.cwd, c.path); err != nil || got != c.want {
			t.Errorf("%s from %s on %s: %q, %v; want %q", c.path, c.cwd, c.host.Root, got, err, c.want)
		}
	}
	for _, p := range []string{`\\?\C:\Users\u\repo\x`, `\\server\share\x`, `GITHUB~1\x`, `x.go:stream`, `...\x`, `.. \x`, `C:\Users\U~1\repo\x`} {
		if got, err := windows.Path(`C:\Users\u\repo`, p); err == nil {
			t.Errorf("%s: %q, want an error", p, got)
		}
	}
	if got, err := linux.Path("", ".github/x"); err == nil {
		t.Errorf("a relative path with no cwd: %q, want an error", got)
	}
}
