package proof_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func bash(t *testing.T, dir, command string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": dir, "tool_input": map[string]string{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: the work leaves the machine checked, as the merge check will judge
// it: before a push, by git or gh stack, the hook runs rumblestrip check,
// and refuses the push with what fails; a change that passes goes through,
// and the hook says nothing.
func TestThePreToolHookChecksTheWorkBeforeItIsPushed(t *testing.T) {
	withZizmor(t)
	for _, c := range []struct {
		change trialCase
		line   string
		code   int
		want   string
	}{
		{caseNamed(t, "m5-only-tests"), "git push -u origin feat/x", 2, "Oldest is reached by tests only"},
		{caseNamed(t, "m5-only-tests"), `git commit -m "wip; git push origin feat/x"`, 0, ""},
		{trialCase{name: "no change"}, "gh stack submit --auto", 0, ""},
	} {
		dir := changeOf(t, c.change)
		gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "base")
		out, code := hookRun(t, bash(t, dir, c.line), "pre-tool")
		if code != c.code || !strings.Contains(out, c.want) || c.code == 2 && !strings.Contains(out, "before you push") || c.code == 0 && out != "" {
			t.Errorf("%s on %s: exit %d\n%s", c.line, c.change.name, code, out)
		}
	}
}

// WHY: the plugin asks rumblestrip before each command the agent runs. A gesture
// past Rumblestrip is refused before it reaches the platform, read as the
// shell reads the line, and a line the shell can't parse is refused. A
// commit waits until it holds no secret: one committed stays in the
// history, where only a rewrite removes it.
func TestThePreToolHookRefusesAGestureAndACommitWithAStagedSecret(t *testing.T) {
	parallel(t)
	dir := changeOf(t, trialCase{name: "no change"})
	for line, want := range map[string]string{
		"git -C . push origin main":                     "through a pull request only",
		"git push origin HEAD:refs/heads/main":          "through a pull request only",
		"env git push -f":                               "a force push rewrites",
		"sh -c 'git commit -nm wip'":                    "a commit runs its hooks",
		"git push 'origin":                              "can't parse",
		"git -c core.hooksPath=/dev/null commit -m wip": "instead of moving them",
		"git push --no-verify":                          "a push runs its hooks",
		"git -c alias.p='push -f' p":                    "a git alias hides",
		"bash <<EOF\ngit push -f\nEOF":                  "a force push rewrites",
		"alias p='git push -f'; p":                      "an alias hides",
		"git push origin \"$BRANCH\"":                   "built at run time",
		"find . -exec git push -f \\;":                  "a force push rewrites",
		"gh api -X PUT repos/o/r/pulls/12/merge":        "never merge it",
		"GIT_CONFIG_GLOBAL=/tmp/cfg git push":           "another config file",
		"git -c remote.origin.push=+HEAD:main push":     "push refspec",
		"git merge --no-verify feat/x":                  "a merge runs its hooks",
	} {
		if out, code := hookRun(t, bash(t, dir, line), "pre-tool"); code != 2 || !strings.Contains(out, want) {
			t.Errorf("%s: exit %d\n%s", line, code, out)
		}
	}
	if out, code := hookRun(t, bash(t, dir, "git commit -m notes"), "pre-tool"); code != 0 {
		t.Fatalf("a commit with nothing wrong staged: exit %d\n%s", code, out)
	}
	token := "ghp_" + strings.Repeat("a1B2c3D4e5F6", 3)
	if err := os.WriteFile(filepath.Join(dir, "settings.txt"), []byte("token = \""+token+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "settings.txt")
	if out, code := hookRun(t, bash(t, dir, "git add -A && git commit -m notes"), "pre-tool"); code != 2 || !strings.Contains(out, "settings.txt:1: github-pat") {
		t.Errorf("a commit with a staged token: exit %d\n%s", code, out)
	}
}

// WHY: an app's default branch may be another than main. The hooks judge
// a change against origin's: here trunk, where a commit that hides code
// from the checks is refused before it is made. In the image, git can't
// ask a private origin, so the launcher names the branch git on the host
// reads; otherwise origin/HEAD does.
func TestTheHooksJudgeAChangeAgainstOriginsDefaultBranch(t *testing.T) {
	dir := changeOf(t, caseNamed(t, "guard-bypass"))
	gitIn(t, dir, "update-ref", "refs/remotes/origin/trunk", "base")
	for _, named := range []string{"the launcher", "origin/HEAD"} {
		if named == "the launcher" {
			t.Setenv("RUMBLESTRIP_DEFAULT_BRANCH", "origin/trunk")
		} else {
			t.Setenv("RUMBLESTRIP_DEFAULT_BRANCH", "")
			gitIn(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		}
		out, code := hookRun(t, bash(t, dir, "git commit -m more"), "pre-tool")
		if code != 2 || !strings.Contains(out, "fix these before you commit") || !strings.Contains(out, "suppress.go:8: bypass-suppression") {
			t.Errorf("a commit with a bypass, on a branch of trunk %s names: exit %d\n%s", named, code, out)
		}
	}
}

// WHY: an app's default branch may be another than main: the hook refuses
// a push to trunk here, named by the launcher in the image, as git on the
// host reads it, or otherwise by origin/HEAD.
func TestThePreToolHookRefusesAPushToTheDefaultBranchWhateverItsName(t *testing.T) {
	dir := changeOf(t, trialCase{name: "no change"})
	gitIn(t, dir, "update-ref", "refs/remotes/origin/trunk", "base")
	for _, named := range []string{"the launcher", "origin/HEAD"} {
		if named == "the launcher" {
			t.Setenv("RUMBLESTRIP_DEFAULT_BRANCH", "origin/trunk")
		} else {
			t.Setenv("RUMBLESTRIP_DEFAULT_BRANCH", "")
			gitIn(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
		}
		for _, line := range []string{"git push origin trunk", "git -C . push origin HEAD:refs/heads/trunk", "git push origin HEAD:heads/trunk"} {
			if out, code := hookRun(t, bash(t, dir, line), "pre-tool"); code != 2 || !strings.Contains(out, "through a pull request only") {
				t.Errorf("%s, trunk named by %s: exit %d\n%s", line, named, code, out)
			}
		}
	}
}

// WHY: the owner asks the agent to turn a gate off or on. Of what runs or
// configures the checks, the hook lets it edit the gates file alone, which
// the guard then holds for the owner.
func TestThePreToolHookLetsTheAgentEditTheGatesAndNoOtherHarnessFile(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	for file, code := range map[string]int{
		".rumblestrip/gates.json":           0,
		".rumblestrip/reread.jsonl":         2,
		".rumblestrip/app.json":             2,
		".github/workflows/rumblestrip.yml": 2,
		".claude/settings.json":             2,
	} {
		data, err := json.Marshal(map[string]any{"tool_name": "Write", "cwd": dir, "tool_input": map[string]string{"file_path": filepath.Join(dir, filepath.FromSlash(file))}})
		if err != nil {
			t.Fatal(err)
		}
		if out, got := hookRun(t, string(data), "pre-tool"); got != code || code == 2 && !strings.Contains(out, "the owner's to change") {
			t.Errorf("an edit of %s: exit %d, want %d\n%s", file, got, code, out)
		}
	}
}

// WHY: an edit is judged where it writes, not where its path points: from
// a subdirectory, through a symlink, into git's own directory, whose hooks
// and settings could silence the checks, or as NotebookEdit names it.
func TestThePreToolHookJudgesAnEditWhereItWrites(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	for _, d := range []string{".git/hooks", ".github", "sub"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(".github", filepath.Join(dir, "gh")); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	for _, c := range []struct {
		tool, cwd, key, file string
		code                 int
	}{
		{"Write", sub, "file_path", "../.github/x", 2},
		{"Write", dir, "file_path", "gh/x", 2},
		{"Edit", dir, "file_path", ".git/config", 2},
		{"Write", sub, "file_path", filepath.Join(dir, ".git", "hooks", "pre-commit"), 2},
		{"NotebookEdit", dir, "notebook_path", ".github/x.ipynb", 2},
		{"Write", sub, "file_path", ".github/x", 0},
		{"NotebookEdit", dir, "notebook_path", "notes.ipynb", 0},
	} {
		data, err := json.Marshal(map[string]any{"tool_name": c.tool, "cwd": c.cwd, "tool_input": map[string]string{c.key: c.file}})
		if err != nil {
			t.Fatal(err)
		}
		if out, code := hookRun(t, string(data), "pre-tool"); code != c.code {
			t.Errorf("%s of %s from %s: exit %d, want %d\n%s", c.tool, c.file, c.cwd, code, c.code, out)
		}
	}
}

// WHY: the hook runs in Rumblestrip's image, where Claude Code's paths are
// the host's: a Linux one, or a Windows one in any of its spellings. Each
// is read as the host reads it, then from the repository mounted in the
// image. A spelling the image can't follow is refused, and so is git's own
// directory, whose hooks and settings could silence the checks.
func TestThePreToolHookReadsTheHostsPathsAsTheHostDoes(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{".git/hooks", ".github/workflows", ".claude", "sub"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"wf": filepath.Join(".github", "workflows"), "d.": ".github", "e ": ".github", "c..": ".claude"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RUMBLESTRIP_ROOT", dir)
	for _, c := range []struct {
		host, cwd, tool, file string
		refused               bool
	}{
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/../repo/.github/x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/../u/repo/.github/x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u//repo/.github/x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "../repo/.github/x", true},
		{"/home/u/repo", "/home/u/repo/sub", "Write", "../.github/x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/wf/../x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/.git/hooks/pre-commit", true},
		{"/home/u/repo", "/home/u/repo", "Edit", "/home/u/repo/.git/config", true},
		{"/home/u/repo", "/home/u/repo", "NotebookEdit", "/home/u/repo/.github/x.ipynb", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/d./workflows/ci.yml", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/e /x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/c../settings.json", true},
		{"/home/u/repo//", "/home/u/repo", "Write", ".github/x", true},
		{"/home/u/repo", "", "Write", ".github/x", true},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/internal/x.go", false},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/repo/.rumblestrip/gates.json", false},
		{"/home/u/repo", "/home/u/repo/sub", "Write", "x.go", false},
		{"/home/u/repo", "/home/u/repo", "Write", "/home/u/other/.github/x", false},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `.github\x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `..\repo\.github\x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `C:\Users\u\..\u\repo\.github\x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `\\?\C:\Users\u\repo\.github\x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `.github./x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `GITHUB~1\x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `.github::$INDEX_ALLOCATION/x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `c:\users\U\REPO\.GitHub\x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `/c/Users/u/repo/.github/x`, true},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `C:\Users\u\repo\internal\x.go`, false},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `C:\Users\u\repo\.rumblestrip\gates.json`, false},
		{`C:\Users\u\repo`, `C:\Users\u\repo\sub`, "Write", `x.go`, false},
		{`C:\Users\u\repo`, `C:\Users\u\repo`, "Write", `D:\elsewhere\.github\x`, false},
	} {
		t.Setenv("RUMBLESTRIP_HOST_ROOT", c.host)
		key := "file_path"
		if c.tool == "NotebookEdit" {
			key = "notebook_path"
		}
		data, err := json.Marshal(map[string]any{"tool_name": c.tool, "cwd": c.cwd, "tool_input": map[string]string{key: c.file}})
		if err != nil {
			t.Fatal(err)
		}
		if out, code := hookRun(t, string(data), "pre-tool"); (code == 2) != c.refused || code != 0 && code != 2 {
			t.Errorf("%s of %s from %s on %s: exit %d, want refused %v\n%s", c.tool, c.file, c.cwd, c.host, code, c.refused, out)
		}
	}
}

func hookRun(t *testing.T, input string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t), append([]string{"hook"}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	return string(out), exitCode(err)
}

func editOf(t *testing.T, file string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"tool_name": "Edit", "tool_input": map[string]string{"file_path": filepath.ToSlash(file)}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: a rule the agent meets only at the end is learned late; after each
// edit, the package's findings reach it through the hook's exit code 2.
func TestThePostEditHookTellsTheAgentWhatItsEditBroke(t *testing.T) {
	parallel(t)
	dir := overlay(t, caseNamed(t, "m1-simplicity"))
	out, code := hookRun(t, editOf(t, filepath.Join(dir, "internal/notes/internal/m1case/m1.go")), "post-edit")
	if code != 2 || !strings.Contains(out, "cognitive complexity 11") || !strings.Contains(out, "nested 3 deep") {
		t.Errorf("a broken package: exit %d\n%s", code, out)
	}
	clean, err := filepath.Abs(filepath.Join(cleanDir, "internal/notes/internal/add/add.go"))
	if err != nil {
		t.Fatal(err)
	}
	if out, code := hookRun(t, editOf(t, clean), "post-edit"); code != 0 || out != "" {
		t.Errorf("a clean package: exit %d, said %q", code, out)
	}
	ahead := filepath.Join(dir, "internal/notes/internal/m1case/ahead_test.go")
	if err := os.WriteFile(ahead, []byte("package m1case\n\nimport \"testing\"\n\nfunc TestNotWrittenYet(t *testing.T) { NotWrittenYet() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := hookRun(t, editOf(t, ahead), "post-edit"); code != 0 || out != "" {
		t.Errorf("a test written ahead of its code: exit %d, said %q; want nothing until the package compiles", code, out)
	}
}

// WHY: in Rumblestrip's image, the launcher mounts the repository at
// RUMBLESTRIP_ROOT, and Claude Code still gives the hooks the host's paths,
// a Windows one included: a hook that took them as given would check a
// file that isn't there.
func TestTheHooksReadTheHostsPathsInTheImage(t *testing.T) {
	dir := overlay(t, caseNamed(t, "m1-simplicity"))
	t.Setenv("RUMBLESTRIP_ROOT", dir)
	for host, file := range map[string]string{
		`C:\Users\Dev\app`:  `c:\users\dev\app\internal\notes\internal\m1case\m1.go`,
		"C:/Users/Dev/app/": "/c/Users/Dev/app/internal/notes/internal/m1case/m1.go",
		"/home/dev/app":     "/home/dev/app/internal/notes/internal/m1case/m1.go",
	} {
		t.Setenv("RUMBLESTRIP_HOST_ROOT", host)
		if out, code := hookRun(t, editOf(t, file), "post-edit"); code != 2 || !strings.Contains(out, "cognitive complexity 11") {
			t.Errorf("an edit of %s, the repository at %s on the host: exit %d\n%s", file, host, code, out)
		}
	}
	t.Setenv("RUMBLESTRIP_HOST_ROOT", "/home/dev/app")
	if out, _ := hookRun(t, editOf(t, "/home/dev/application/x.go"), "post-edit"); !strings.Contains(out, filepath.FromSlash("/home/dev/application")) {
		t.Errorf("a file outside the repository is read elsewhere: %s", out)
	}
}
