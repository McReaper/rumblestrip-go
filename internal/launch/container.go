package launch

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

// state is the checkout's container's state, or "" when there is none.
func (l *Launcher) state(ctx context.Context) string {
	out := l.Docker.Output(ctx, "inspect", "--format", "{{.State.Status}}", l.Repo.Container())
	if out.Code != 0 {
		return ""
	}
	return strings.TrimSpace(string(out.Stdout))
}

func (l *Launcher) running(ctx context.Context) bool {
	return l.state(ctx) == "running"
}

// start starts the checkout's container, which runs until its session ends:
// the end hook stops it, and a session's start stops one that a session
// left without that hook.
//
// WHY: --rm removes a container once it stops, so one that is there but
// not running is another hook's, starting; one that never runs is removed,
// for the next call to start afresh.
func (l *Launcher) start(ctx context.Context) error {
	out := l.Docker.Output(ctx, l.runArgs()...)
	if out.Code == 0 {
		return nil
	}
	failed := errors.New(strings.TrimSpace(string(out.Stderr)))
	for range 10 {
		switch l.state(ctx) {
		case "running":
			return nil
		case "":
			return failed
		}
		l.Pause(time.Second)
	}
	l.Docker.Output(ctx, "rm", "--force", l.Repo.Container())
	return failed
}

// WHY: a linked worktree's git directory lies in the main checkout's, which
// the container mounts at /git; GIT_DIR and GIT_WORK_TREE tell git there
// where the worktree's is, as git reads them before any .git.
func (l *Launcher) runArgs() []string {
	r := l.Repo
	args := []string{
		"run", "--detach", "--rm", "--init", "--name", r.Container(),
		"--mount", "type=bind,source=" + r.Root + ",target=/work", "--volume", "rumblestrip-go:/go",
	}
	if r.Worktree != "" {
		args = append(args, "--mount", "type=bind,source="+r.Common+",target=/git",
			"--env", "GIT_DIR=/git/"+r.Worktree, "--env", "GIT_WORK_TREE=/work")
	}
	if l.User != "" {
		args = append(args, "--user", l.User)
	}
	return append(args, r.Image(), "sleep", "infinity")
}

// exec runs rumblestrip args in the container, where the command runs in
// the checkout, given in as its input.
//
// WHY: Claude Code gives a hook the host's paths, which the hook in the
// image reads against RUMBLESTRIP_HOST_ROOT; git there takes the checkout's
// line endings as git here does.
func (l *Launcher) exec(ctx context.Context, in io.Reader, args []string) (int, error) {
	r := l.Repo
	a := []string{
		"exec", "--interactive", "--workdir", "/work/" + r.Prefix,
		"--env", "RUMBLESTRIP_HOST_ROOT=" + r.Root, "--env", "RUMBLESTRIP_ROOT=/work",
		"--env", "GIT_CONFIG_COUNT=1", "--env", "GIT_CONFIG_KEY_0=core.autocrlf", "--env", "GIT_CONFIG_VALUE_0=" + r.Autocrlf,
		r.Container(), "rumblestrip",
	}
	return l.Docker.Attached(ctx, IO{In: in, Out: l.IO.Out, Err: l.IO.Err}, append(a, args...)...)
}

func (l *Launcher) stop(ctx context.Context, container string) {
	l.Docker.Output(ctx, "stop", "--time", "0", container)
}

var ours = regexp.MustCompile(`^rumblestrip-[0-9]+-[0-9a-f]{12}$`)

// stopLeftovers stops each of Rumblestrip's containers no check runs in,
// but the checkout's, which this session goes on with: what sessions left
// that ended without their end hook, when the terminal closed or Claude
// Code crashed.
func (l *Launcher) stopLeftovers(ctx context.Context) {
	out := l.Docker.Output(ctx, "ps", "--format", "{{.Names}}")
	if out.Code != 0 {
		return
	}
	for c := range strings.FieldsSeq(string(out.Stdout)) {
		if ours.MatchString(c) && c != l.Repo.Container() && l.idle(ctx, c) {
			l.stop(ctx, c)
		}
	}
}

// idle reports whether no check runs in container c: Docker lists its
// processes, and a check's is rumblestrip.
func (l *Launcher) idle(ctx context.Context, c string) bool {
	out := l.Docker.Output(ctx, "top", c, "-o", "pid,comm")
	if out.Code != 0 {
		return false
	}
	for line := range strings.Lines(string(out.Stdout)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == "rumblestrip" {
			return false
		}
	}
	return true
}
