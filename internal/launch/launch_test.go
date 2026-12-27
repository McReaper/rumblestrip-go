package launch_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const pull = "Rumblestrip's image for the version this repository pins, abababababab, isn't on this machine: run rumblestrip setup, which pulls it."

// WHY: until rumblestrip setup has pulled the pin's image, the agent never
// works unchecked: every hook refuses with exit code 2, the one Claude Code
// blocks on, but setup itself, its output read by a filter or not, and a
// session's start, which tells the agent why. Nothing starts or pulls
// behind the user's back.
func TestEveryHookRefusesUntilSetupButSetupItself(t *testing.T) {
	r := newRig(t)
	for _, c := range []struct {
		who, input string
		args       []string
		code       int
		out, err   string
	}{
		{"a command", bash("go test ./..."), []string{"hook", "pre-tool"}, 2, "", "rumblestrip: " + pull + "\n"},
		{"rumblestrip setup", bash("rumblestrip setup"), []string{"hook", "pre-tool"}, 0, "", ""},
		{"rumblestrip setup, read by tail", bash("rumblestrip setup 2>&1 | tail -50"), []string{"hook", "pre-tool"}, 0, "", ""},
		{"rumblestrip setup and a push", bash("rumblestrip setup; git push origin main"), []string{"hook", "pre-tool"}, 2, "", "rumblestrip: " + pull + "\n"},
		{"an edit", `{"tool_name":"Edit","tool_input":{"file_path":"/home/dev/app/main.go"}}`, []string{"hook", "post-edit"}, 2, "", "rumblestrip: " + pull + "\n"},
		{"a session's start", "{}", []string{"hook", "session-start"}, 0, pull + " Until then, Rumblestrip refuses every command and edit but rumblestrip setup.\n", ""},
		{"rumblestrip check", "", []string{"check"}, 2, "", "rumblestrip: " + pull + "\n"},
	} {
		got := r.run(t, c.input, c.args...)
		if got.code != c.code || got.out != c.out || got.err != c.err {
			t.Errorf("before setup, %s ended %d, printed %q and %q; want %d, %q and %q", c.who, got.code, got.out, got.err, c.code, c.out, c.err)
		}
	}
	for _, call := range r.calls() {
		if strings.HasPrefix(call, "run ") || strings.HasPrefix(call, "pull ") || strings.HasPrefix(call, "exec ") {
			t.Errorf("before setup, the launcher called docker %s", call)
		}
	}
}

// WHY: where the image can't run, every check says why: a machine that
// isn't x86-64, a submodule, Docker missing or stopped.
func TestTheChecksSayWhyTheImageCantRunHere(t *testing.T) {
	for _, c := range []struct {
		who  string
		set  func(*rig)
		want string
	}{
		{"an arm64 machine", func(r *rig) { r.arch = "arm64" }, "built for x86-64 only, and this machine is arm64."},
		{"a submodule", func(r *rig) { r.repo.Submodule = true }, "can't use a submodule's git directory: work in a clone of the submodule's repository."},
		{"no Docker", func(r *rig) { r.docker.missing = true }, "through Docker, which isn't installed: ask the user to install it, then run rumblestrip setup."},
		{"Docker stopped", func(r *rig) { r.docker.down = true }, "rumblestrip: Docker isn't running: ask the user to start it."},
	} {
		r := newRig(t).pulled()
		c.set(r)
		if got := r.run(t, bash("ls"), "hook", "pre-tool"); got.code != 2 || !strings.HasSuffix(strings.TrimSpace(got.err), c.want) {
			t.Errorf("on %s, a hook ended %d: %q, want %q", c.who, got.code, got.err, c.want)
		}
	}
}

// WHY: the agent acts on GitHub as the App alone: while it can't, every
// hook refuses, saying why, as before setup, and a session's start tells
// it. A command the agent runs itself, which doesn't reach GitHub, runs.
func TestTheHooksRefuseWhileTheAgentCantActAsTheApp(t *testing.T) {
	r := newRig(t).pulled()
	r.identity = errors.New("the key of the App isn't on this machine")
	why := "The agent acts on GitHub as the App this repository names, and can't now: the key of the App isn't on this machine."
	if got := r.run(t, bash("gh pr create"), "hook", "pre-tool"); got.code != 2 || got.err != "rumblestrip: "+why+"\n" {
		t.Errorf("a command ended %d: %q", got.code, got.err)
	}
	if got := r.run(t, bash("rumblestrip setup"), "hook", "pre-tool"); got.code != 0 {
		t.Errorf("rumblestrip setup ended %d: %q", got.code, got.err)
	}
	if got := r.run(t, "{}", "hook", "session-start"); got.code != 0 || !strings.HasPrefix(got.out, why+" Until then") {
		t.Errorf("a session's start ended %d: %q", got.code, got.out)
	}
	if got := r.run(t, "", "guard"); got.code != 0 || got.out != "ran rumblestrip guard\n" {
		t.Errorf("guard ended %d: %q %q", got.code, got.out, got.err)
	}
}

// WHY: app, init and the rest run on the host as they are: the launcher
// leaves them to the caller.
func TestTheLauncherLeavesWhatRunsOnTheHost(t *testing.T) {
	r := newRig(t).pulled()
	for _, args := range [][]string{{"app", "installations"}, {"init"}, {}} {
		if got := r.run(t, "", args...); got.handled {
			t.Errorf("rumblestrip %v went to the launcher", args)
		}
	}
	if calls := r.calls(); len(calls) != 0 {
		t.Errorf("leaving them, the launcher called docker %v", calls)
	}
	exec := "exec --interactive --workdir /work/ --env RUMBLESTRIP_HOST_ROOT=/home/dev/app --env RUMBLESTRIP_ROOT=/work --env GIT_CONFIG_COUNT=1 --env GIT_CONFIG_KEY_0=core.autocrlf --env GIT_CONFIG_VALUE_0=false " + r.repo.Container() + " rumblestrip review"
	if got := r.run(t, "", "review"); !got.handled || !slices.Contains(r.calls(), exec) {
		t.Errorf("review ran %+v", got)
	}
}

// WHY: git in the image has none of the user's credentials to ask a
// private origin its default branch: the checks there take the one git on
// the host names.
func TestTheChecksInTheImageTakeTheHostsDefaultBranch(t *testing.T) {
	r := newRig(t).pulled()
	r.repo.DefaultBranch = "origin/trunk"
	exec := "--env GIT_CONFIG_VALUE_0=false --env RUMBLESTRIP_DEFAULT_BRANCH=origin/trunk " + r.repo.Container() + " rumblestrip hook session-start"
	got := r.run(t, "{}", "hook", "session-start")
	if calls := r.calls(); got.code != 0 || !slices.ContainsFunc(calls, func(c string) bool { return strings.HasSuffix(c, exec) }) {
		t.Errorf("the session's start ended %d, docker called %q", got.code, calls)
	}
}
