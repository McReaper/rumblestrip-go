package launch_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// WHY: setup pulls the pin's image, installs gh stack once, at the version
// Rumblestrip was tried with, and checks that the agent can act as the App,
// then says so; gh stack already there, whatever its version, stays.
func TestSetupPullsTheImageAndInstallsGhStack(t *testing.T) {
	r := newRig(t)
	got := r.run(t, "", "setup")
	want := "Rumblestrip abababababab is set up: its checks run in " + r.repo.Image() + ", and gh stack is installed.\n"
	if got.code != 0 || got.out != want || !r.docker.images[r.repo.Image()] {
		t.Errorf("setup ended %d: %q %q, want %q and the image pulled", got.code, got.out, got.err, want)
	}
	if !slices.Contains(r.gh.calls, "extension install github/gh-stack --pin v0.3.0") {
		t.Errorf("setup didn't install gh stack: %q", r.gh.calls)
	}
	r.gh.calls = nil
	r.run(t, "", "setup")
	if slices.ContainsFunc(r.gh.calls, func(c string) bool { return strings.HasPrefix(c, "extension install") }) {
		t.Errorf("setup installed gh stack again: %q", r.gh.calls)
	}
}

// WHY: setup refuses where the checks can't run, or the agent couldn't act
// as the App, and says what the user does: start Docker, install or update
// gh, whose versions before 2.97 show most of the agent's token.
func TestSetupSaysWhatTheUserFixes(t *testing.T) {
	for _, c := range []struct {
		who  string
		set  func(*rig)
		want string
	}{
		{"Docker stopped", func(r *rig) { r.docker.down = true }, "rumblestrip: Docker isn't running: ask the user to start it, then run rumblestrip setup again.\n"},
		{"no gh", func(r *rig) { r.gh.missing = true }, "rumblestrip: the agent opens pull requests with gh, the GitHub CLI, which isn't installed: ask the user to install it, then run rumblestrip setup.\n"},
		{"gh 2.89", func(r *rig) { r.gh.version = "2.89.0" }, "rumblestrip: gh 2.89 shows most of the agent's token in gh auth status: ask the user to update gh to 2.97 or later, then run rumblestrip setup.\n"},
		{"gh 1.99", func(r *rig) { r.gh.version = "1.99.0" }, "rumblestrip: gh 1.99 shows most of the agent's token in gh auth status: ask the user to update gh to 2.97 or later, then run rumblestrip setup.\n"},
		{"no App", func(r *rig) { r.identity = errors.New("this repository names none: the owner runs rumblestrip init") }, "rumblestrip: The agent acts on GitHub as the App this repository names, and can't now: this repository names none: the owner runs rumblestrip init.\n"},
		{"an arm64 machine", func(r *rig) { r.arch = "arm64" }, "rumblestrip: Rumblestrip's checks run in its image, built for x86-64 only, and this machine is arm64.\n"},
	} {
		r := newRig(t)
		c.set(r)
		if got := r.run(t, "", "setup"); got.code != 1 || got.err != c.want {
			t.Errorf("setup with %s ended %d: %q, want %q", c.who, got.code, got.err, c.want)
		}
	}
	r := newRig(t)
	r.gh.version = "2.89.0"
	r.run(t, "", "setup")
	if r.docker.images[r.repo.Image()] {
		t.Error("setup pulled the image with a gh that would show the token")
	}
}
