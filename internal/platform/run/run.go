// Package run starts the external tools Rumblestrip drives.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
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
type Cmd struct {
	Dir    string
	Env    []string
	Argv   []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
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

// Run runs c. It returns an error only when the command could not run; a
// non-zero exit is reported in Output.Code.
func Run(ctx context.Context, c Cmd) (Output, error) {
	argv := c.Argv
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(append(cmd.Environ(), NoWorkspace), c.Env...)
	cmd.Stdin = c.Stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := Output{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		out.Code = exit.ExitCode()
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("%s: %w", argv[0], err)
	}
	return out, nil
}

// Attached runs c with its output going straight to c.Stdout and c.Stderr,
// as it comes, and returns its exit code. It returns an error only when the
// command could not run.
func Attached(ctx context.Context, c Cmd) (int, error) {
	cmd := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(append(cmd.Environ(), NoWorkspace), c.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 0, fmt.Errorf("%s: %w", c.Argv[0], err)
	}
	return 0, nil
}
