package launch_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: a Docker that keeps its containers and images in maps, and says how
// it was called: missing has docker not installed, down not running; a
// container named in busy runs a check; failRun is why docker run fails,
// starting a container left starting; the check in the container ends with
// code, or stops its container when gone.
type fakeDocker struct {
	missing, down, gone bool
	failRun, starting   string
	code                int
	images              map[string]bool
	states              map[string]string
	busy                map[string]bool
	calls               []string
	input               []string
}

func newDocker() *fakeDocker {
	return &fakeDocker{images: map[string]bool{}, states: map[string]string{}, busy: map[string]bool{}}
}

func (f *fakeDocker) Installed() bool { return !f.missing }

func (f *fakeDocker) Output(_ context.Context, args ...string) run.Output {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) == 0 {
		return run.Output{Code: 1, Stderr: []byte("no command")}
	}
	if f.down {
		return run.Output{Code: 1, Stderr: []byte("Cannot connect to the Docker daemon")}
	}
	last := args[len(args)-1]
	switch args[0] {
	case "version":
		return run.Output{}
	case "image":
		return answer(f.images[last], "")
	case "inspect":
		s, ok := f.states[last]
		return answer(ok, s+"\n")
	case "run":
		return f.run(args)
	case "rm", "stop":
		delete(f.states, last)
		return run.Output{}
	case "ps":
		return run.Output{Stdout: []byte(strings.Join(f.running(), "\n") + "\n")}
	case "top":
		return f.top(args[1])
	}
	return run.Output{Code: 1}
}

func answer(ok bool, stdout string) run.Output {
	if !ok {
		return run.Output{Code: 1, Stderr: []byte("No such object")}
	}
	return run.Output{Stdout: []byte(stdout)}
}

func (f *fakeDocker) run(args []string) run.Output {
	name := args[slices.Index(args, "--name")+1]
	if f.failRun != "" {
		if f.starting != "" {
			f.states[name] = f.starting
		}
		return run.Output{Code: 125, Stderr: []byte(f.failRun + "\n")}
	}
	f.states[name] = "running"
	return run.Output{}
}

func (f *fakeDocker) running() []string {
	var names []string
	for name, s := range f.states {
		if s == "running" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (f *fakeDocker) top(c string) run.Output {
	if _, ok := f.states[c]; !ok {
		return answer(false, "")
	}
	out := "PID                 COMMAND\n1                   docker-init\n2                   sleep\n"
	if f.busy[c] {
		out += "3                   rumblestrip\n"
	}
	return run.Output{Stdout: []byte(out)}
}

func (f *fakeDocker) Attached(_ context.Context, s launch.IO, args ...string) (int, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) < 2 {
		return 1, errors.New("no such command")
	}
	switch args[0] {
	case "pull":
		f.images[args[1]] = true
		return 0, nil
	case "exec":
		return f.exec(s, args)
	}
	return 1, errors.New("no such command")
}

func (f *fakeDocker) exec(s launch.IO, args []string) (int, error) {
	in, err := io.ReadAll(s.In)
	if err != nil {
		return 0, err
	}
	f.input = append(f.input, string(in))
	if f.gone {
		clear(f.states)
		return 1, nil
	}
	cmd := args[slices.Index(args, "rumblestrip")+1:]
	if _, err := fmt.Fprintln(s.Out, "ran rumblestrip "+strings.Join(cmd, " ")); err != nil {
		return 0, err
	}
	return f.code, nil
}

// WHY: a gh that answers --version with version, and lists gh stack once
// it is installed, or isn't on the machine at all.
type fakeGH struct {
	version string
	stack   bool
	missing bool
	calls   []string
}

func (g *fakeGH) run(_ context.Context, args ...string) (run.Output, error) {
	g.calls = append(g.calls, strings.Join(args, " "))
	if g.missing {
		return run.Output{}, errors.New("gh: executable file not found")
	}
	switch strings.Join(args, " ") {
	case "--version":
		return run.Output{Stdout: []byte("gh version " + g.version + " (2026-11-25)\n")}, nil
	case "extension list":
		if g.stack {
			return run.Output{Stdout: []byte("gh stack\tgithub/gh-stack\tv0.3.0\n")}, nil
		}
		return run.Output{}, nil
	}
	if len(args) > 1 && args[0] == "extension" && args[1] == "install" {
		g.stack = true
	}
	return run.Output{}, nil
}

const pin = "abababababababababababababababababababab"

// WHY: a launcher for a checkout at /home/dev/app, its image pulled or
// not, the agent able to act as the App unless identity says why not.
type rig struct {
	docker   *fakeDocker
	gh       *fakeGH
	identity error
	gitFiles string
	repo     launch.Repo
	user     string
	arch     string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return &rig{
		docker: newDocker(), gh: &fakeGH{version: "2.106.0"},
		gitFiles: t.TempDir(), user: "1000:1000", arch: "amd64",
		repo: launch.Repo{Root: "/home/dev/app", Pin: pin, Autocrlf: "false"},
	}
}

func (r *rig) pulled() *rig {
	r.docker.images[r.repo.Image()] = true
	return r
}

type result struct {
	code     int
	handled  bool
	out, err string
}

func (r *rig) run(t *testing.T, input string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	l := launch.Launcher{
		Repo: r.repo, Docker: r.docker, Arch: r.arch, User: r.user,
		IO:       launch.IO{In: strings.NewReader(input), Out: &out, Err: &errOut},
		Identity: func(context.Context) error { return r.identity },
		GH:       r.gh.run, Self: "/home/dev/.cache/rumblestrip/" + pin + "/rumblestrip",
		GitFiles: r.gitFiles, Pause: func(time.Duration) {},
	}
	code, handled, err := l.Run(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	return result{code, handled, out.String(), errOut.String()}
}

// WHY: each look shows what docker was called with since the last one.
func (r *rig) calls() []string {
	c := r.docker.calls
	r.docker.calls = nil
	return c
}

func bash(command string) string {
	return `{"tool_name":"Bash","tool_input":{"command":"` + command + `"}}`
}
