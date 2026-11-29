// Package launch is the plugin's side of rumblestrip on the agent's
// machine, at the version the repository pins: the checks run in
// Rumblestrip's image of that version, in a container that lasts the
// session, and app and init run here, with the user's credentials. Until
// rumblestrip setup has pulled the image, and while the agent can't act as
// the App the repository names, the hooks refuse every command and edit but
// setup: the agent never works unchecked, nor as the owner.
package launch

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// ErrNoPin is returned for a repository whose rumblestrip.yml pins no
// Rumblestrip version.
var ErrNoPin = errors.New("pins no Rumblestrip version: the owner runs rumblestrip init")

// Repo is the checkout a command runs in, as the launcher needs it.
type Repo struct {
	Root     string // the checkout's top level, as git names it
	Prefix   string // where the command runs, from Root, ending in /
	Pin      string // the commit rumblestrip.yml pins
	Autocrlf string // core.autocrlf here, which git in the image takes too
	// Worktree is the git directory of a linked worktree, from the main
	// checkout's, "worktrees/<name>"; empty in a main checkout.
	Worktree  string
	Common    string // the main checkout's git directory, for a worktree
	Submodule bool   // a submodule's checkout, whose git directory names it by its host path
}

var pinned = regexp.MustCompile(`rumblestrip-go/\.github/workflows/rumblestrip-check\.yml@([0-9a-f]{40})`)

// Load reads the checkout dir is in.
func Load(ctx context.Context, dir string) (Repo, error) {
	root, err := git.Toplevel(ctx, dir)
	if err != nil {
		return Repo{}, errors.New("not in a git repository")
	}
	r := Repo{Root: root}
	m := pinned.FindSubmatch(workflow(root))
	if m == nil {
		return Repo{}, fmt.Errorf("%s/.github/workflows/rumblestrip.yml %w", root, ErrNoPin)
	}
	r.Pin = string(m[1])
	prefix, err := git.Run(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return Repo{}, err
	}
	r.Prefix = strings.TrimSpace(prefix)
	r.Autocrlf = config(ctx, dir, "core.autocrlf")
	if r.Autocrlf == "" {
		r.Autocrlf = "false"
	}
	return r, r.readWorktree(ctx)
}

// WHY: a linked worktree's .git is a file naming its git directory, inside
// the main checkout's; a submodule's names its working tree by its host
// path, which the image can't reach.
func (r *Repo) readWorktree(ctx context.Context) error {
	info, err := os.Stat(filepath.Join(r.Root, ".git"))
	if err != nil {
		return fmt.Errorf("read the checkout's .git: %w", err)
	}
	if info.IsDir() {
		return nil
	}
	if config(ctx, r.Root, "core.worktree") != "" {
		r.Submodule = true
		return nil
	}
	gitdir, err := git.Run(ctx, r.Root, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return err
	}
	common, err := git.Run(ctx, r.Root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	r.Common = strings.TrimSpace(common)
	r.Worktree = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(gitdir), r.Common), "/")
	return nil
}

// workflow is the checkout's rumblestrip.yml, or nothing when it can't be read.
func workflow(root string) []byte {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	data, rerr := dir.ReadFile(".github/workflows/rumblestrip.yml")
	if err := errors.Join(rerr, dir.Close()); err != nil {
		return nil
	}
	return data
}

// config is git's value for key, or "" when it has none.
func config(ctx context.Context, dir, key string) string {
	v, err := git.Run(ctx, dir, "config", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

// Short is the pin as people read it, its first twelve digits.
func (r Repo) Short() string { return r.Pin[:12] }

// Image is Rumblestrip's image of the pin.
func (r Repo) Image() string { return "ghcr.io/mcreaper/rumblestrip:sha-" + r.Pin }

// Container names the checkout's container for the pin: one a checkout and
// a version, whichever session asks.
func (r Repo) Container() string {
	return "rumblestrip-" + strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(r.Root))), 10) + "-" + r.Short()
}
