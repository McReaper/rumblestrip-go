package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The version of gh stack Rumblestrip was tried with. One already there,
// whatever its version, is the user's own and stays.
const ghStack = "v0.3.0"

// setup sets the machine up for the pin: the plugin installed this binary
// already; setup pulls the image, installs gh stack, and checks that the
// agent can act as the App.
func (l *Launcher) setup(ctx context.Context) int {
	why := l.unfit()
	if why == "" && !l.dockerUp(ctx) {
		why = "Docker isn't running: ask the user to start it, then run rumblestrip setup again."
	}
	if why == "" {
		why = l.checkGH(ctx)
	}
	if why != "" {
		return l.fail(why)
	}
	if code, err := l.Docker.Attached(ctx, IO{Out: l.IO.Out, Err: l.IO.Err}, "pull", l.Repo.Image()); err != nil || code != 0 {
		return l.fail("Docker couldn't pull " + l.Repo.Image() + ": ask the user to look into it, then run rumblestrip setup again.")
	}
	if why := l.installGHStack(ctx); why != "" {
		return l.fail(why)
	}
	if err := l.Identity(ctx); err != nil {
		return l.fail(fmt.Sprintf("The agent acts on GitHub as the App this repository names, and can't now: %v.", err))
	}
	l.say(l.IO.Out, "Rumblestrip "+l.Repo.Short()+" is set up: its checks run in "+l.Repo.Image()+", and gh stack is installed.")
	return 0
}

func (l *Launcher) fail(why string) int {
	l.say(l.IO.Err, "rumblestrip: "+why)
	return 1
}

var ghVersion = regexp.MustCompile(`(?m)^gh version ([0-9]+)\.([0-9]+)`)

// WHY: before 2.97, gh auth status hides a token only after its last _,
// and an App's token holds _ inside: the agent's gh holds the App's, and
// would show most of it.
func (l *Launcher) checkGH(ctx context.Context) string {
	out, err := l.GH(ctx, "--version")
	if err != nil {
		return "the agent opens pull requests with gh, the GitHub CLI, which isn't installed: ask the user to install it, then run rumblestrip setup."
	}
	v := "of an unknown version"
	if m := ghVersion.FindStringSubmatch(string(out.Stdout)); m != nil {
		v = m[1] + "." + m[2]
		major, err1 := strconv.Atoi(m[1])
		minor, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil && (major > 2 || major == 2 && minor >= 97) {
			return ""
		}
	}
	return "gh " + v + " shows most of the agent's token in gh auth status: ask the user to update gh to 2.97 or later, then run rumblestrip setup."
}

func (l *Launcher) installGHStack(ctx context.Context) string {
	if out, err := l.GH(ctx, "extension", "list"); err == nil && strings.Contains(string(out.Stdout), "github/gh-stack") {
		return ""
	}
	out, err := l.GH(ctx, "extension", "install", "github/gh-stack", "--pin", ghStack)
	if err == nil && out.Code == 0 {
		return ""
	}
	return "gh couldn't install gh stack: " + strings.TrimSpace(string(out.Stderr))
}

// writeEnvLine has Claude Code ask this binary for the App's environment
// before each of the agent's commands, once however often the session
// resumes.
//
// WHY: the agent's gh and git act as the App whichever gh it runs: app env
// prints the App's token, for this repository alone, and its bot. With none
// to be had, GH_TOKEN holds a token that works nowhere, never the owner's
// account, and the hooks refuse, saying why.
func (l *Launcher) writeEnvLine() error {
	if l.EnvFile == "" {
		return nil
	}
	if data, err := os.ReadFile(l.EnvFile); err == nil && strings.Contains(string(data), " app env ") {
		return nil
	}
	f, err := os.OpenFile(l.EnvFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", l.EnvFile, err)
	}
	line := `eval "$("` + filepath.ToSlash(l.Self) + `" app env 2>/dev/null || echo export GH_TOKEN=rumblestrip-no-app-token GITHUB_TOKEN=rumblestrip-no-app-token)"`
	_, werr := f.WriteString(line + "\n")
	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("write %s: %w", l.EnvFile, err)
	}
	return nil
}
