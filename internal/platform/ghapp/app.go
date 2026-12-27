package ghapp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// ErrNoApp is returned for a repository that names no App, when none is
// given.
var ErrNoApp = errors.New("the agent acts on GitHub as the App its repository names in " + RepoFile + ", and this repository names none: the owner runs rumblestrip init, which names one, or gives one with --client-id and --key, or RUMBLESTRIP_APP_CLIENT_ID and RUMBLESTRIP_APP_KEY")

// App is a GitHub App a command acts as: its Client ID, its private key
// file, and the installation it acts through, the repository's when zero.
type App struct {
	ClientID     string
	Key          string
	Installation int64
}

// EnvApp is the App the environment gives: RUMBLESTRIP_APP_CLIENT_ID,
// RUMBLESTRIP_APP_KEY and RUMBLESTRIP_APP_INSTALLATION.
func EnvApp() *App {
	o := &App{ClientID: os.Getenv("RUMBLESTRIP_APP_CLIENT_ID"), Key: os.Getenv("RUMBLESTRIP_APP_KEY")}
	if id, err := strconv.ParseInt(os.Getenv("RUMBLESTRIP_APP_INSTALLATION"), 10, 64); err == nil {
		o.Installation = id
	}
	return o
}

// JWT is a token that authenticates as the App, once Resolve found it.
func (o *App) JWT(ctx context.Context) (string, error) {
	if err := o.Resolve(ctx); err != nil {
		return "", err
	}
	key, err := LoadKey(o.Key)
	if err != nil {
		return "", err
	}
	return JWT(o.ClientID, key, time.Now())
}

// Resolve fills in what the App wasn't given: the App the repository at
// the working directory names, and the key this machine keeps for it.
//
// WHY: the agent's commands ask for the App before each one, with nothing
// given. The repository names its App, in a file the owner commits, and
// the machine keeps that App's key: a clone acts as the App its
// repository names, on any machine, and no key goes into git.
func (o *App) Resolve(ctx context.Context) error {
	if o.ClientID == "" {
		id, err := NamedApp(ctx)
		if err != nil {
			return err
		}
		o.ClientID = id
	}
	if o.Key != "" {
		return nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("the App's key: %w", err)
	}
	o.Key = MachineKey(config, o.ClientID)
	if _, err := os.Stat(o.Key); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the key of the App %s isn't on this machine: put it at %s, or give it with --key or RUMBLESTRIP_APP_KEY", o.ClientID, o.Key)
	}
	return nil
}

// NamedApp is the Client ID of the App the repository at the working
// directory names, or ErrNoApp.
func NamedApp(ctx context.Context) (string, error) {
	top, err := git.Toplevel(ctx, ".")
	if err != nil {
		return "", fmt.Errorf("which App: %w", err)
	}
	id, err := RepoApp(top)
	if errors.Is(err, ErrNoRepoApp) {
		return "", ErrNoApp
	}
	return id, err
}

// Exports is env as shell: a line that exports each variable, quoted.
func Exports(env []string) string {
	var b strings.Builder
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&b, "export %s='%s'\n", k, strings.ReplaceAll(v, "'", `'\''`))
	}
	return b.String()
}

// RepoBot is the App's bot on the repository the working directory is a
// clone of, with a token that opens it alone, kept until it expires.
//
// WHY: the App acts on the repository the command runs in, the agent's
// clone, and its token opens that one alone.
func (o *App) RepoBot(ctx context.Context) (Bot, error) {
	if err := o.Resolve(ctx); err != nil {
		return Bot{}, err
	}
	repo, err := git.OriginRepo(ctx, ".")
	if err != nil {
		return Bot{}, fmt.Errorf("which repository: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Bot{}, fmt.Errorf("where to keep the token: %w", err)
	}
	g := Grant{ClientID: o.ClientID, Repo: repo}
	if b, ok := CachedBot(cache, g, time.Now()); ok {
		return b, nil
	}
	jwt, err := o.JWT(ctx)
	if err != nil {
		return Bot{}, err
	}
	b, err := NewClient().Mint(ctx, jwt, Scope{Installation: o.Installation, Repo: repo})
	if err != nil {
		return Bot{}, err
	}
	return b, SaveBot(cache, g, b)
}
