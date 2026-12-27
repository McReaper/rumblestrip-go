package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
	"github.com/spf13/cobra"
)

// WHY: the plugin's relay checks this number before it hands a call over,
// and says who updates what when the two differ. It changes only when the
// way the relay calls this binary does.
const pluginProtocol = 1

// WHY: the plugin's relay hands each of its calls to this binary, the
// version the repository pins. The launcher runs the hooks and the checks
// in the pin's image; the rest, app and init, runs here as it is.
func pluginCommand(out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use: "plugin", Short: "Run one of the Claude Code plugin's calls", Hidden: true, DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && args[0] == "protocol" {
				_, err := fmt.Fprintln(out, pluginProtocol)
				return err
			}
			return runPlugin(cmd, out, args)
		},
	}
}

func runPlugin(cmd *cobra.Command, out io.Writer, args []string) error {
	ctx := cmd.Context()
	repo, err := launch.Load(ctx, ".")
	if err != nil {
		if _, werr := fmt.Fprintln(cmd.ErrOrStderr(), "rumblestrip:", err); werr != nil {
			return werr
		}
		return exitCode(2)
	}
	l, err := newLauncher(repo, launch.IO{In: cmd.InOrStdin(), Out: out, Err: cmd.ErrOrStderr()})
	if err != nil {
		return err
	}
	code, handled, err := l.Run(ctx, args)
	switch {
	case err != nil:
		return err
	case !handled:
		r := root(out)
		r.SetArgs(args)
		return r.ExecuteContext(ctx)
	case code != 0:
		return exitCode(code)
	}
	return nil
}

func newLauncher(repo launch.Repo, s launch.IO) (*launch.Launcher, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("where this binary is: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("where to keep the worktrees' .git: %w", err)
	}
	return &launch.Launcher{
		Repo: repo, Docker: launch.CLI{}, IO: s, Arch: runtime.GOARCH, User: hostUser(),
		Identity: identity, GH: ghAsUser, Self: self,
		GitFiles: filepath.Join(cache, "rumblestrip-go", "gitfiles"), Pause: time.Sleep,
	}, nil
}

// WHY: the checks write into the checkout as its owner; Docker Desktop on
// Windows maps the files' owner itself.
func hostUser() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	return strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
}

func identity(ctx context.Context) error {
	_, err := ghapp.EnvApp().RepoBot(ctx)
	return err
}

// WHY: gh's extensions are the user's, and installing one touches no
// repository: gh runs as the user, whatever token the agent's commands hold.
func ghAsUser(ctx context.Context, args ...string) (run.Output, error) {
	return run.Run(ctx, run.Cmd{Env: []string{"GH_TOKEN=", "GITHUB_TOKEN="}, Argv: append([]string{"gh"}, args...)})
}
