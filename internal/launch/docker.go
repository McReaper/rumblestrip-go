package launch

import (
	"context"
	"io"
	"os/exec"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Docker is what the launcher asks of Docker.
type Docker interface {
	// Installed reports whether the docker command is on the PATH.
	Installed() bool
	// Output runs docker with args and returns what it printed. A docker
	// that can't run ends -1, and says why on stderr.
	Output(ctx context.Context, args ...string) run.Output
	// Attached runs docker with args, its input and output the given ones,
	// and returns its exit code.
	Attached(ctx context.Context, io IO, args ...string) (int, error)
}

// IO is a command's standard streams.
type IO struct {
	In       io.Reader
	Out, Err io.Writer
}

// CLI is Docker through its command, docker.
type CLI struct{}

// Installed reports whether the docker command is on the PATH.
func (CLI) Installed() bool {
	_, err := exec.LookPath("docker")
	return err == nil
}

// Output runs docker with args and returns what it printed.
func (CLI) Output(ctx context.Context, args ...string) run.Output {
	out, err := run.Run(ctx, run.Cmd{Argv: append([]string{"docker"}, args...)})
	if err != nil {
		return run.Output{Stderr: []byte(err.Error()), Code: -1}
	}
	return out
}

// Attached runs docker with args on the given streams.
func (CLI) Attached(ctx context.Context, s IO, args ...string) (int, error) {
	return run.Attached(ctx, run.Cmd{Argv: append([]string{"docker"}, args...), Stdin: s.In, Stdout: s.Out, Stderr: s.Err})
}
