package launch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
	"github.com/McReaper/rumblestrip-go/internal/pretool"
)

// Launcher runs one of the plugin's commands in the checkout Repo names.
type Launcher struct {
	Repo   Repo
	Docker Docker
	IO     IO
	Arch   string // the machine's, as Go names it: the image is amd64's
	User   string // the uid:gid the image runs as, empty on Windows
	// Identity says why the agent can't act as the App the repository
	// names, or nil when it can.
	Identity func(context.Context) error
	// GH runs gh as the user, whatever token the agent's commands hold.
	GH   func(ctx context.Context, args ...string) (run.Output, error)
	Self string // this binary, which the agent's commands ask for the App's environment
	// GitFiles holds, for a linked worktree's container, the .git it reads
	// in place of the worktree's.
	GitFiles string
	Pause    func(time.Duration)

	failed error
}

// Run runs args and returns its exit code, or false when the command isn't
// the launcher's but runs here as it is: app, init. Its error is a write
// that failed.
func (l *Launcher) Run(ctx context.Context, args []string) (int, bool, error) {
	code, ok := l.dispatch(ctx, args)
	return code, ok, l.failed
}

func (l *Launcher) dispatch(ctx context.Context, args []string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "setup":
		return l.setup(ctx), true
	case "hook":
		return l.hook(ctx, args), true
	case "check", "docs", "guard", "mutate", "review", "spec", "sweep":
		return l.inImage(ctx, args, nil), true
	}
	return 0, false
}

// WHY: a message the launcher can't write is lost to the agent: Run
// returns the first write that failed.
func (l *Launcher) say(w io.Writer, line string) {
	if _, err := io.WriteString(w, line+"\n"); err != nil && l.failed == nil {
		l.failed = fmt.Errorf("write: %w", err)
	}
}

type hookCall struct {
	kind  string
	input []byte
}

func (l *Launcher) hook(ctx context.Context, args []string) int {
	h := &hookCall{}
	if len(args) > 1 {
		h.kind = args[1]
	}
	input, err := io.ReadAll(l.IO.In)
	if err != nil {
		return l.refuse(h, "the hook's input can't be read: "+err.Error())
	}
	h.input = input
	if h.kind == "pre-tool" || h.kind == "post-edit" {
		if h.input, err = l.hostPaths(input); err != nil {
			return l.refuse(h, "the hook's paths can't be resolved on this machine ("+err.Error()+"), so the call may reach what is the owner's: use a path that resolves")
		}
	}
	switch h.kind {
	case "session-start":
		l.stopLeftovers(ctx)
	case "session-end":
		l.stop(ctx, l.Repo.Container())
		return 0
	}
	code := l.inImage(ctx, args, h)
	if code != 0 || h.kind != "pre-tool" {
		return code
	}
	return l.asTheApp(h)
}

// WHY: with the container up, the image is there and the machine fits it:
// a hook pays one docker inspect, and docker exec.
func (l *Launcher) inImage(ctx context.Context, args []string, h *hookCall) int {
	up := l.running(ctx)
	if why := l.blocked(ctx, up, h != nil); why != "" {
		return l.refuse(h, why)
	}
	if !up {
		if err := l.start(ctx); err != nil {
			return l.refuse(h, "Rumblestrip's container didn't start: "+err.Error())
		}
	}
	in := l.IO.In
	if h != nil {
		in = bytes.NewReader(h.input)
	}
	code, err := l.exec(ctx, in, args)
	if err != nil {
		return l.refuse(h, "Rumblestrip's container can't run the check: "+err.Error())
	}
	if code != 0 && !l.running(ctx) {
		return l.refuse(h, "Rumblestrip's container stopped during the check: run it again.")
	}
	return code
}

func (l *Launcher) blocked(ctx context.Context, up, hook bool) string {
	if !up {
		if why := l.unfit(); why != "" {
			return why
		}
		if why := l.noImage(ctx); why != "" {
			return why
		}
	}
	if !hook {
		return ""
	}
	if err := l.Identity(ctx); err != nil {
		return fmt.Sprintf("The agent acts on GitHub as the App this repository names, and can't now: %v.", err)
	}
	return ""
}

// WHY: Claude Code refuses a tool call on exit code 2 and shows the agent
// the hook's stderr; at a session's start, it shows the agent what the hook
// printed. rumblestrip setup is the way out, so it goes through.
func (l *Launcher) refuse(h *hookCall, why string) int {
	switch {
	case h != nil && h.kind == "session-start":
		l.say(l.IO.Out, why+" Until then, Rumblestrip refuses every command and edit but rumblestrip setup.")
		return 0
	case h != nil && h.kind == "pre-tool" && h.setupOnly():
		return 0
	}
	l.say(l.IO.Err, "rumblestrip: "+why)
	return 2
}

func (h *hookCall) setupOnly() bool {
	var in struct {
		Tool  string `json:"tool_name"`
		Input struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(h.input, &in) != nil {
		return false
	}
	return in.Tool == "Bash" && pretool.SetupOnly(in.Input.Command)
}

// WHY: the image is amd64's, and git takes a submodule's working tree from
// its git directory, which names it by its path on the host.
func (l *Launcher) unfit() string {
	switch {
	case l.Arch != "amd64":
		return "Rumblestrip's checks run in its image, built for x86-64 only, and this machine is " + l.Arch + "."
	case l.Repo.Submodule:
		return "Rumblestrip's checks run in its image, which can't use a submodule's git directory: work in a clone of the submodule's repository."
	case !l.Docker.Installed():
		return "Rumblestrip's checks run in its image, through Docker, which isn't installed: ask the user to install it, then run rumblestrip setup."
	}
	return ""
}

func (l *Launcher) noImage(ctx context.Context) string {
	if l.Docker.Output(ctx, "image", "inspect", l.Repo.Image()).Code == 0 {
		return ""
	}
	if !l.dockerUp(ctx) {
		return "Docker isn't running: ask the user to start it."
	}
	return "Rumblestrip's image for the version this repository pins, " + l.Repo.Short() + ", isn't on this machine: run rumblestrip setup, which pulls it."
}

func (l *Launcher) dockerUp(ctx context.Context) bool {
	return l.Docker.Output(ctx, "version").Code == 0
}
