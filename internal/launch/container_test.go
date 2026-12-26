package launch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// WHY: the first check starts the checkout's container, as the user but on
// Windows; the next ones go on with it, for one docker inspect and their
// docker exec, the image not looked at again. A hook gets its input, and the
// check's exit code is the command's.
func TestTheFirstCheckStartsTheContainerAndTheNextOnesGoOnWithIt(t *testing.T) {
	r := newRig(t).pulled()
	got := r.run(t, bash("ls"), "hook", "pre-tool")
	run := "run --detach --rm --init --name " + r.repo.Container() + " --mount type=bind,source=/home/dev/app,target=/work --volume rumblestrip-go:/go --user 1000:1000 " + r.repo.Image() + " sleep infinity"
	if calls := r.calls(); got.code != 0 || !slices.Contains(calls, run) {
		t.Errorf("the first hook ended %d, and called docker:\n%s\nwant %s", got.code, strings.Join(calls, "\n"), run)
	}
	if r.docker.input[0] != bash("ls") {
		t.Errorf("the hook in the image read %q, want the hook's input", r.docker.input[0])
	}
	got = r.run(t, bash("go test ./..."), "hook", "pre-tool")
	calls := r.calls()
	if got.code != 0 || len(calls) != 2 || !strings.HasPrefix(calls[0], "inspect ") || !strings.HasPrefix(calls[1], "exec ") {
		t.Errorf("a hook with the container up ended %d, and called docker %q", got.code, calls)
	}
	r.docker.code = 2
	if got := r.run(t, bash("git push origin main"), "hook", "pre-tool"); got.code != 2 {
		t.Errorf("a refusal in the image ended %d", got.code)
	}
	win := newRig(t).pulled()
	win.user = ""
	win.run(t, "", "check")
	if calls := strings.Join(win.calls(), "\n"); !strings.Contains(calls, "run --detach ") || strings.Contains(calls, "--user") {
		t.Errorf("on Windows, the container started with:\n%s", calls)
	}
}

// WHY: a linked worktree's container mounts the main checkout's git
// directory, and, over the worktree's .git, which names the host's path, a
// .git naming the worktree's place there. No GIT_DIR reaches the
// repositories the checkout's own tests make. Without that .git, the
// container doesn't start.
func TestAWorktreesContainerReadsTheMainCheckoutsGitDirectory(t *testing.T) {
	r := newRig(t).pulled()
	r.repo.Worktree, r.repo.Common = "worktrees/tags", "/home/dev/app/.git"
	r.repo.Root, r.repo.Prefix = "/home/dev/tags", "internal/"
	r.run(t, "", "guard")
	calls := strings.Join(r.calls(), "\n")
	gitFile := filepath.Join(r.gitFiles, r.repo.Container())
	for _, want := range []string{
		" --mount type=bind,source=/home/dev/tags,target=/work ",
		" --mount type=bind,source=/home/dev/app/.git,target=/git --mount type=bind,source=" + gitFile + ",target=/work/.git ",
		"exec --interactive --workdir /work/internal/ ",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("the worktree's container lacks %q:\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "GIT_DIR") {
		t.Errorf("the worktree's container sets GIT_DIR:\n%s", calls)
	}
	if data, err := os.ReadFile(gitFile); err != nil || string(data) != "gitdir: /git/worktrees/tags\n" {
		t.Errorf("the container's .git reads %q (%v)", data, err)
	}
	blocked := newRig(t).pulled()
	blocked.repo.Worktree, blocked.repo.Common = "worktrees/tags", "/home/dev/app/.git"
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	blocked.gitFiles = filepath.Join(file, "gitfiles")
	if got := blocked.run(t, "", "guard"); got.code != 2 || !strings.HasPrefix(got.err, "rumblestrip: Rumblestrip's container didn't start: create ") {
		t.Errorf("with no place for the container's .git, guard ended %d: %q", got.code, got.err)
	}
}

// WHY: a check whose container stopped under it, or never started, is
// refused and says why, and rumblestrip setup still goes through, the
// hook's input read once whatever docker read of it. A container another
// hook is starting is waited for.
func TestACheckWithoutItsContainerIsRefused(t *testing.T) {
	for _, c := range []struct {
		who  string
		set  func(*fakeDocker)
		want string
	}{
		{"gone during the check", func(d *fakeDocker) { d.gone = true }, "rumblestrip: Rumblestrip's container stopped during the check: run it again.\n"},
		{"failing to start", func(d *fakeDocker) { d.failRun = "no space left on device" }, "rumblestrip: Rumblestrip's container didn't start: no space left on device\n"},
		{"stuck starting", func(d *fakeDocker) { d.failRun, d.starting = "Conflict", "created" }, "rumblestrip: Rumblestrip's container didn't start: Conflict\n"},
	} {
		r := newRig(t).pulled()
		c.set(r.docker)
		if got := r.run(t, bash("ls"), "hook", "pre-tool"); got.code != 2 || got.err != c.want {
			t.Errorf("with the container %s, a hook ended %d: %q, want %q", c.who, got.code, got.err, c.want)
		}
		if got := r.run(t, bash("rumblestrip setup"), "hook", "pre-tool"); got.code != 0 {
			t.Errorf("with the container %s, rumblestrip setup ended %d: %q", c.who, got.code, got.err)
		}
	}
	r := newRig(t).pulled()
	r.docker.failRun, r.docker.starting = "Conflict", "running"
	if got := r.run(t, bash("ls"), "hook", "pre-tool"); got.code != 0 || !strings.HasPrefix(got.out, "ran rumblestrip hook pre-tool\n") {
		t.Errorf("with the container another hook started, a hook ended %d: %q %q", got.code, got.out, got.err)
	}
	stuck := newRig(t).pulled()
	stuck.docker.failRun, stuck.docker.starting = "Conflict", "created"
	stuck.run(t, bash("ls"), "hook", "pre-tool")
	if calls := stuck.calls(); calls[len(calls)-1] != "rm --force "+stuck.repo.Container() {
		t.Errorf("a container that never runs isn't removed: %q", calls)
	}
}

// WHY: a session's end stops the checkout's container, whatever runs in it,
// and says nothing, Docker running or not. A session's start stops the
// containers sessions left, but its checkout's, which it goes on with,
// those a check runs in, and any container not Rumblestrip's.
func TestContainersStopWithTheirSession(t *testing.T) {
	r := newRig(t).pulled()
	own, left, busy, other := r.repo.Container(), "rumblestrip-1-0123456789ab", "rumblestrip-2-0123456789ab", "rumblestrip-notes"
	for _, c := range []string{own, left, busy, other} {
		r.docker.states[c] = "running"
	}
	r.docker.busy[busy] = true
	r.run(t, "{}", "hook", "session-start")
	for c, up := range map[string]bool{own: true, left: false, busy: true, other: true} {
		if _, ok := r.docker.states[c]; ok != up {
			t.Errorf("after a session's start, %s is up: %t, want %t", c, ok, up)
		}
	}
	r.docker.busy[own] = true
	if got := r.run(t, `{"reason":"prompt_input_exit"}`, "hook", "session-end"); got.code != 0 || got.out+got.err != "" || r.docker.states[own] != "" {
		t.Errorf("a session's end ended %d, %q, and left the checkout's container %q", got.code, got.out+got.err, r.docker.states[own])
	}
	r.docker.down = true
	if got := r.run(t, `{"reason":"other"}`, "hook", "session-end"); got.code != 0 || got.out+got.err != "" {
		t.Errorf("with Docker down, a session's end ended %d: %q", got.code, got.out+got.err)
	}
}

// WHY: a symlink outside the repository can lead into it, and the image
// sees neither: the launcher resolves the hook's paths on the host, and
// hands the image the root's own, as RUMBLESTRIP_HOST_ROOT names it. A path
// that leads nowhere is refused before the image reads it. An input that
// holds no paths goes as it is.
func TestTheHooksPathsAreResolvedOnTheHost(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".github"), 0o750); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"r": root, "gone": filepath.Join(root, "missing.yml")} {
		if err := os.Symlink(target, filepath.Join(outside, link)); err != nil {
			t.Fatal(err)
		}
	}
	r := newRig(t).pulled()
	r.repo.Root = root
	link := filepath.Join(outside, "r")
	got := r.run(t, `{"tool_name":"Write","cwd":"`+link+`","tool_input":{"file_path":"`+link+`/.github/x","content":"y"}}`, "hook", "pre-tool")
	want := `{"cwd":"` + root + `","tool_input":{"content":"y","file_path":"` + root + `/.github/x"},"tool_name":"Write"}`
	if got.code != 0 || len(r.docker.input) != 1 || r.docker.input[0] != want {
		t.Errorf("an edit through a symlink ended %d; the image read %q, want %q", got.code, r.docker.input, want)
	}
	if got := r.run(t, "null", "hook", "pre-tool"); got.code != 0 || r.docker.input[len(r.docker.input)-1] != "null" {
		t.Errorf("an input of null ended %d; the image read %q, want it as it is", got.code, r.docker.input)
	}
	r.docker.input = r.docker.input[:1]
	for _, file := range []string{filepath.Join(outside, "gone"), filepath.Join(outside, "gone", "x")} {
		got = r.run(t, `{"tool_name":"Write","cwd":"`+root+`","tool_input":{"file_path":"`+file+`"}}`, "hook", "pre-tool")
		if got.code != 2 || !strings.Contains(got.err, "can't be resolved on this machine") || len(r.docker.input) != 1 {
			t.Errorf("an edit through a symlink that leads nowhere, %s, ended %d: %s", file, got.code, got.err)
		}
	}
}

func writeTo(t *testing.T, cwd, file string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"tool_name": "Write", "cwd": cwd, "tool_input": map[string]string{"file_path": file}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: on Windows, a path from "\" or Git Bash's "/c/" isn't absolute, and
// joined to the cwd it would name another place than Windows writes: the
// launcher refuses it. On Linux, "\" starts a name, which it refuses too.
func TestARootedPathTheHostDoesntCallAbsoluteIsRefused(t *testing.T) {
	r := newRig(t).pulled()
	r.repo.Root = t.TempDir()
	got := r.run(t, writeTo(t, r.repo.Root, `\Users\u\repo\.github\x`), "hook", "pre-tool")
	if got.code != 2 || !strings.Contains(got.err, "from the drive's root") || len(r.docker.input) != 0 {
		t.Errorf("a path from \\ ended %d: %s", got.code, got.err)
	}
}
