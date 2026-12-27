package launch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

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

// WHY: the checkout's container runs until its session ends: the end hook
// stops it, and a session's start stops one a session left without it.
// --rm removes a container once it stops, so one that is there but not
// running is another hook's, starting; one that never runs is removed, for
// the next call to start afresh.
func (l *Launcher) start(ctx context.Context) error {
	gitFile, err := l.gitFile()
	if err != nil {
		return err
	}
	out := l.Docker.Output(ctx, l.runArgs(gitFile)...)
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

// WHY: a linked worktree's .git names its git directory, inside the main
// checkout's, by the host's path. The container mounts the main checkout's
// at /git and, over the worktree's .git, a file naming the worktree's place
// there. GIT_DIR would say it as well, but would reach the repositories the
// checkout's own tests make too.
func (l *Launcher) gitFile() (string, error) {
	if l.Repo.Worktree == "" {
		return "", nil
	}
	if err := os.MkdirAll(l.GitFiles, 0o700); err != nil {
		return "", fmt.Errorf("create %s: %w", l.GitFiles, err)
	}
	path := filepath.Join(l.GitFiles, l.Repo.Container())
	if err := os.WriteFile(path, []byte("gitdir: /git/"+l.Repo.Worktree+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
}

func (l *Launcher) runArgs(gitFile string) []string {
	r := l.Repo
	args := []string{
		"run", "--detach", "--rm", "--init", "--name", r.Container(),
		"--mount", "type=bind,source=" + r.Root + ",target=/work", "--volume", "rumblestrip-go:/go",
	}
	if gitFile != "" {
		args = append(args, "--mount", "type=bind,source="+r.Common+",target=/git",
			"--mount", "type=bind,source="+gitFile+",target=/work/.git")
	}
	if l.User != "" {
		args = append(args, "--user", l.User)
	}
	return append(args, r.Image(), "sleep", "infinity")
}

// WHY: Claude Code gives a hook the host's paths, which the hook in the
// image reads against RUMBLESTRIP_HOST_ROOT; git there takes the checkout's
// line endings as git here does, and the default branch git here names.
func (l *Launcher) exec(ctx context.Context, in io.Reader, args []string) (int, error) {
	r := l.Repo
	a := []string{
		"exec", "--interactive", "--workdir", "/work/" + r.Prefix,
		"--env", "RUMBLESTRIP_HOST_ROOT=" + r.Root, "--env", "RUMBLESTRIP_ROOT=/work",
		"--env", "GIT_CONFIG_COUNT=1", "--env", "GIT_CONFIG_KEY_0=core.autocrlf", "--env", "GIT_CONFIG_VALUE_0=" + r.Autocrlf,
	}
	if r.DefaultBranch != "" {
		a = append(a, "--env", DefaultBranchEnv+"="+r.DefaultBranch)
	}
	a = append(a, r.Container(), "rumblestrip")
	return l.Docker.Attached(ctx, IO{In: in, Out: l.IO.Out, Err: l.IO.Err}, append(a, args...)...)
}

func (l *Launcher) stop(ctx context.Context, container string) {
	l.Docker.Output(ctx, "stop", "--time", "0", container)
}

var ours = regexp.MustCompile(`^rumblestrip-[0-9]+-[0-9a-f]{12}$`)

// WHY: a session that ended without its end hook, when the terminal closed
// or Claude Code crashed, left its container up. This session goes on with
// the checkout's, and a check running elsewhere is another session's.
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

// WHY: Docker lists a container's processes, and a check's is rumblestrip.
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
