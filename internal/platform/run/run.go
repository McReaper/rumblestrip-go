// Package run starts the external tools Rumblestrip drives, each with a
// deadline.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Output is what a finished command printed and how it exited.
type Output struct {
	Stdout []byte
	Stderr []byte
	Code   int
}

// Cmd is a command to run: where, the variables it adds to the caller's
// environment and NoWorkspace, its argv, and what it reads on its standard
// input, if anything. Attached writes its output to Stdout and Stderr.
// Timeout is how long it may run: its tool's Deadline when zero, and as
// long as the caller lets it when NoDeadline. Foreign runs the change's
// own program, with Env alone, in a process group its deadline kills.
type Cmd struct {
	Dir     string
	Env     []string
	Argv    []string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Timeout time.Duration
	Foreign bool
}

// NoDeadline, as a Cmd's Timeout, lets it run until it ends or the caller
// stops it.
//
// WHY: a command someone runs by hand, its streams theirs, can rightly take
// longer than any tool's deadline, gh run watch say; they interrupt it
// themselves.
const NoDeadline time.Duration = -1

// Limit is how long c may run, and false when it has no deadline.
func (c Cmd) Limit() (time.Duration, bool) {
	switch {
	case c.Timeout == NoDeadline:
		return 0, false
	case c.Timeout > 0:
		return c.Timeout, true
	}
	return Deadline(c.Argv), true
}

// Deadline is how long argv may run before it is stopped, by its tool and
// the go command's or docker's subcommand.
//
// WHY: a hung tool would hang the hook or the gate that started it. Each
// bound is well past the tool's slowest honest run. CI gives a gate 30
// minutes. go test runs a whole module's tests, and go-mutesting runs them
// once a mutant. docker exec runs any of Rumblestrip's commands, mutate
// included. The analyses load the whole module, and gitleaks may read its
// whole history. The rest answer within seconds.
func Deadline(argv []string) time.Duration {
	tool, sub := strings.TrimSuffix(argv[0][strings.LastIndexAny(argv[0], `/\`)+1:], ".exe"), ""
	if len(argv) > 1 {
		sub = argv[1]
	}
	switch {
	case tool == "docker" && sub == "exec":
		return 3 * time.Hour
	case tool == "go-mutesting":
		return 2 * time.Hour
	case tool == "go" && sub == "test":
		return time.Hour
	case tool == "docker" && sub == "pull", slices.Contains(analyses(), tool):
		return 30 * time.Minute
	}
	return 10 * time.Minute
}

func analyses() []string {
	return []string{"capslock", "deadcode", "gitleaks", "golangci-lint", "govulncheck", "nilaway"}
}

// NoWorkspace is the variable every tool runs with, and every Go package
// loader Rumblestrip calls: it turns any go.work off.
//
// WHY: a go.work can replace what the module builds and move its go,
// toolchain and godebug lines, and go install, as people install the
// program, reads go.mod alone. Each check judges the module go.mod makes.
const NoWorkspace = "GOWORK=off"

// Command runs argv in dir with the caller's environment (see Run).
func Command(ctx context.Context, dir string, argv ...string) (Output, error) {
	return Run(ctx, Cmd{Dir: dir, Argv: argv})
}

// Run runs c. It returns an error when the command could not run, or ran
// past its deadline; a non-zero exit is reported in Output.Code.
func Run(ctx context.Context, c Cmd) (Output, error) {
	ctx, cancel := bounded(ctx, c)
	defer cancel()
	cmd := command(ctx, c)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code, err := outcome(ctx, c.Argv[0], cmd.Run())
	return Output{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), Code: code}, err
}

// Attached runs c with its output going straight to c.Stdout and c.Stderr,
// as it comes, and returns its exit code. It returns an error when the
// command could not run, or ran past its deadline.
func Attached(ctx context.Context, c Cmd) (int, error) {
	ctx, cancel := bounded(ctx, c)
	defer cancel()
	cmd := command(ctx, c)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	return outcome(ctx, c.Argv[0], cmd.Run())
}

func bounded(ctx context.Context, c Cmd) (context.Context, context.CancelFunc) {
	d, ok := c.Limit()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeoutCause(ctx, d, fmt.Errorf("stopped after %s, its deadline: %w", d, context.DeadlineExceeded))
}

// WHY: a tool stopped at its deadline can leave children that hold its
// output open, as go test leaves its test binaries; Wait stops waiting for
// them after WaitDelay.
func command(ctx context.Context, c Cmd) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(append(cmd.Environ(), NoWorkspace), c.Env...)
	if c.Foreign {
		cmd.Env = c.Env
		isolate(cmd)
	}
	cmd.Stdin = c.Stdin
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

// WHY: a tool stopped at its deadline, or as the caller gave up, exits as
// if killed; that is no verdict of the tool's, so it is an error.
func outcome(ctx context.Context, tool string, err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	if ctx.Err() != nil {
		return -1, fmt.Errorf("%s: %w", tool, context.Cause(ctx))
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	return 0, fmt.Errorf("%s: %w", tool, err)
}
