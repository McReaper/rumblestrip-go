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

// WHY: a push answers, as its pull request will, for the lines it changes
// (ADR 15): a finding the base already had, on a line the push leaves,
// refuses nothing.
func TestThePreToolHookPassesAPushThatLeavesTheBasesFindings(t *testing.T) {
	withZizmor(t)
	dir := changeOf(t, caseNamed(t, "m5-only-tests"))
	gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	commitFile(t, dir, map[string]string{"notes.txt": "what the notes app keeps\n"})
	if out, code := hookRun(t, bash(t, dir, "git push -u origin feat/x"), "pre-tool"); code != 0 || out != "" {
		t.Errorf("a push that leaves the base's findings: exit %d, want 0 and nothing said\n%s", code, out)
	}
}

// WHY: the plugin asks rumblestrip before each command the agent runs. A gesture
// past Rumblestrip is refused before it reaches the platform, read as the
// shell reads the line. A commit waits until it holds no secret: one
// committed stays in the history, where only a rewrite removes it.
func TestThePreToolHookRefusesAGestureAndACommitWithAStagedSecret(t *testing.T) {
	parallel(t)
	dir := changeOf(t, trialCase{name: "no change"})
	for line, want := range map[string]string{
		"git -C . push origin main":              "through a pull request only",
		"git push origin HEAD:refs/heads/main":   "through a pull request only",
		"git push -f":                            "a force push rewrites",
		"git commit -n -m wip":                   "a commit runs its hooks",
		"git config core.hooksPath /dev/null":    "instead of moving them",
		"git push --no-verify":                   "a push runs its hooks",
		"gh api -X PUT repos/o/r/pulls/12/merge": "never merge it",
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
		for _, line := range []string{"git push origin trunk", "git -C . push origin HEAD:refs/heads/trunk"} {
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

// WHY: an edit is judged where it writes: from a subdirectory, into git's
// own directory, whose hooks and settings could silence the checks, or as
// NotebookEdit names it.
func TestThePreToolHookJudgesAnEditWhereItWrites(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	for _, d := range []string{".git/hooks", ".github", "sub"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(dir, "sub")
	for _, c := range []struct {
		tool, cwd, key, file string
		code                 int
	}{
		{"Write", sub, "file_path", "../.github/x", 2},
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
