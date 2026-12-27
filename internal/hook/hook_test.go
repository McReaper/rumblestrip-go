package hook_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/hook"
	"github.com/McReaper/rumblestrip-go/internal/launch"
)

// WHY: a clone with a commit on main, which the launcher names as origin's
// default branch, and the change the test stages on it.
// WHY: a Go file whose line silences a linter, written so that this file
// holds no such line.
const suppressed = "package a\n\nfunc A() {} //" + "nolint\n"

func clone(t *testing.T, staged map[string]string) string {
	t.Helper()
	t.Setenv(launch.DefaultBranchEnv, "main")
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "go.mod"), "module example.com/app\n\ngo 1.25\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "app")
	git(t, dir, "switch", "-q", "-c", "feature")
	for name, content := range staged {
		write(t, filepath.Join(dir, name), content)
	}
	git(t, dir, "add", "-A")
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func input(t *testing.T, json string) hook.Input {
	t.Helper()
	h, err := hook.ReadInput(strings.NewReader(json))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func bash(dir, command string) string {
	return `{"cwd": "` + dir + `", "tool_name": "Bash", "tool_input": {"command": "` + command + `"}}`
}

// WHY: the hook says the first reason a call is refused, as Claude Code
// shows it the agent, and nothing when the call may run: a gesture past
// Rumblestrip, then what the commit or the push would carry.
func TestPreToolSaysTheGestureFirstAndNothingForAnAllowedCall(t *testing.T) {
	dir := clone(t, map[string]string{"a.go": suppressed})
	if said := hook.PreTool(t.Context(), input(t, bash(dir, "go test ./...")), check.Options{}); said != "" {
		t.Errorf("go test: the hook says %q, want nothing", said)
	}
	said := hook.PreTool(t.Context(), input(t, bash(dir, "git commit --no-verify -m x")), check.Options{})
	if !strings.HasPrefix(said, "rumblestrip: ") || !strings.HasSuffix(said, "\n") || strings.Contains(said, "fix these before you commit") {
		t.Errorf("a commit that skips its hooks: the hook says %q, want the gesture's refusal alone", said)
	}
}

// WHY: what the merge check refuses outright is stopped before the commit:
// a suppression in the staged lines.
func TestPreToolRefusesACommitThatCarriesABypass(t *testing.T) {
	dir := clone(t, map[string]string{"a.go": suppressed})
	said := hook.PreTool(t.Context(), input(t, bash(dir, "git commit -m x")), check.Options{})
	if !strings.HasPrefix(said, "rumblestrip: fix these before you commit:\na.go:3: bypass-suppression: ") {
		t.Errorf("a commit with a suppression: the hook says %q", said)
	}
}

// WHY: an edit through a path the image can't follow may write the
// owner's files, so it is refused whatever else is said of it.
func TestPreToolRefusesAnEditItCantPlaceBeforeAnythingElse(t *testing.T) {
	t.Setenv("RUMBLESTRIP_HOST_ROOT", "/host/app")
	t.Setenv("RUMBLESTRIP_ROOT", "/work")
	h := input(t, `{"tool_name": "Edit", "tool_input": {"file_path": ".github/workflows/ci.yml"}}`)
	said := hook.PreTool(t.Context(), h, check.Options{})
	if !strings.HasPrefix(said, "rumblestrip: T2: where this edit writes can't be told from the host's path (a relative path, and no directory it starts from)") {
		t.Errorf("an edit by a relative path and no directory: the hook says %q", said)
	}
}

// WHY: a push leaves the machine as the merge check will judge it: what
// fails is said a gate at a time, and a check that can't run refuses the
// push too.
func TestPreToolRunsTheCheckBeforeAPush(t *testing.T) {
	dir := clone(t, nil)
	push := input(t, bash(dir, "git push origin feature"))
	said := hook.PreTool(t.Context(), push, check.Options{Only: []string{"nope"}})
	if !strings.HasPrefix(said, `rumblestrip: the check before the push couldn't run: rumblestrip check: no gate "nope"`) {
		t.Errorf("a check that can't run: the hook says %q", said)
	}
	said = hook.PreTool(t.Context(), push, check.Options{Only: []string{"title"}, Title: "Fixed things."})
	if !strings.HasPrefix(said, "FAIL title\n  ") || !strings.HasSuffix(said, "rumblestrip: 1 gate fails; fix it before you push. Each line says the rule and how to fix it.\n") {
		t.Errorf("a failing gate: the hook says %q", said)
	}
	if said := hook.PreTool(t.Context(), push, check.Options{Only: []string{"title"}, Title: "feat: add notes"}); said != "" {
		t.Errorf("a passing check: the hook says %q, want nothing", said)
	}
}

// WHY: after an edit, the hook judges a Go file's package once it
// compiles; an edit of anything else, or mid-change, says nothing.
func TestPostEditIsQuietButForAGoFileInAModule(t *testing.T) {
	dir := clone(t, map[string]string{"a/a.go": "package a\n\nfunc A() int { return missing }\n", "README.md": "# app\n"})
	for _, file := range []string{"README.md", "a/a.go"} {
		said, err := hook.PostEdit(t.Context(), input(t, `{"tool_name": "Edit", "tool_input": {"file_path": "`+filepath.Join(dir, file)+`"}}`))
		if said != "" || err != nil {
			t.Errorf("%s: the hook says %q, %v; want nothing", file, said, err)
		}
	}
	outside := filepath.Join(t.TempDir(), "x.go")
	if _, err := hook.PostEdit(t.Context(), input(t, `{"tool_name": "Edit", "tool_input": {"file_path": "`+outside+`"}}`)); err == nil {
		t.Error("a Go file in no module: no error")
	}
}

// WHY: a Go file that compiles is judged with its package, by the linters
// and Rumblestrip's analyzers; what breaks goes back to the agent, a gate
// at a time.
func TestPostEditSaysWhatAnEditedPackageBreaks(t *testing.T) {
	dir := clone(t, map[string]string{"a/a.go": nested})
	said, err := hook.PostEdit(t.Context(), input(t, `{"tool_name": "Edit", "tool_input": {"file_path": "`+filepath.Join(dir, "a", "a.go")+`"}}`))
	if err != nil || !strings.Contains(said, "FAIL rumblestrip-vet (linux)\n  a/a.go:8: nesting: M1: control flow nested 3 deep") ||
		!strings.HasSuffix(said, "before you push. Each line says the rule and how to fix it.\n") {
		t.Errorf("an edit nesting three deep: the hook says %q, %v", said, err)
	}
}

const nested = `package a

// Count counts the numbers above one.
func Count(xs []int) int {
	n := 0
	for _, x := range xs {
		if x > 0 {
			if x > 1 {
				n++
			}
		}
	}
	return n
}
`
