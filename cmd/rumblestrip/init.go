package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
	"github.com/spf13/cobra"
)

type initOptions struct {
	owner      string
	ownerEmail string
	version    string
	clientID   string
	app        initrepo.NewApp
	updates    ghapp.App
	updatesBot string
}

func initCommand(out io.Writer) *cobra.Command {
	var o initOptions
	cmd := leaf("init", "As the owner, in the repository's clone: the agent's GitHub App, its installation and the updates App's, the files the repository keeps, the rules GitHub enforces, each step once", func(cmd *cobra.Command) error {
		return runInit(cmd.Context(), out, o)
	})
	flags := cmd.Flags()
	flags.StringVar(&o.owner, "owner", "", "the owner's GitHub login, the code owner of the harness (default: the owner of the repository origin names)")
	flags.StringVar(&o.version, "version", "", "the Rumblestrip release to pin, a tag (default: this binary's own version)")
	flags.StringVar(&o.ownerEmail, "owner-email", "", "the owner's address the agent's commits name them co-author by (default: their GitHub no-reply address)")
	flags.StringVar(&o.clientID, "client-id", os.Getenv("RUMBLESTRIP_APP_CLIENT_ID"), "the Client ID of the App the agent acts as here (default: the one "+ghapp.RepoFile+" names, or whose key this machine keeps; RUMBLESTRIP_APP_CLIENT_ID)")
	flags.StringVar(&o.app.Name, "app-name", "", "the name of the App init creates when there is none, unique on GitHub (default: <owner>-agent)")
	flags.StringVar(&o.app.Org, "org", "", "create that App for this organization rather than your account")
	updatesFlags(cmd, &o.updates)
	cmd.AddCommand(initGitHubCommand(out), initAppCommand(out))
	return cmd
}

// WHY: the owner runs one command, and again after each step it leaves
// them, installing the Apps and pushing the files: it skips what is done,
// the App the repository names or the machine keeps, an installation
// already there, a file the repository has.
func runInit(ctx context.Context, out io.Writer, o initOptions) error {
	repo, err := git.OriginRepo(ctx, ".")
	if err != nil {
		return fmt.Errorf("rumblestrip init: run it in the repository's clone: %w", err)
	}
	if o.owner == "" {
		o.owner, _, _ = strings.Cut(repo, "/")
	}
	app, updates, err := installedApps(ctx, out, initTarget{o, repo})
	if err != nil {
		return err
	}
	o.clientID = app.ClientID
	if o.updatesBot, err = initrepo.BotOf(ctx, updates); err != nil {
		return err
	}
	if err := writeFiles(ctx, out, o); err != nil {
		return err
	}
	return initrepo.ProtectOncePushed(ctx, out, initrepo.GitHub{Repo: repo, Merge: ghapp.App{ClientID: app.ClientID, Key: app.Key}, Updates: *updates})
}

type initTarget struct {
	o    initOptions
	repo string
}

// WHY: GitHub installs an App on a repository only from the owner's
// browser: init waits for the agent's App, then for the updates App.
func installedApps(ctx context.Context, out io.Writer, t initTarget) (app, updates *ghapp.App, err error) {
	if app, err = initrepo.AgentApp(ctx, out, initrepo.Agent{ClientID: t.o.clientID, Owner: t.o.owner, New: t.o.app}); err != nil {
		return nil, nil, err
	}
	if err := initrepo.AwaitInstallation(ctx, out, initrepo.Target{App: app, Repo: t.repo}); err != nil {
		return nil, nil, err
	}
	if updates, err = initrepo.UpdatesApp(t.o.updates); err != nil {
		return nil, nil, fmt.Errorf("rumblestrip init: %w", err)
	}
	return app, updates, initrepo.AwaitInstallation(ctx, out, initrepo.Target{App: updates, Repo: t.repo})
}

func writeFiles(ctx context.Context, out io.Writer, o initOptions) error {
	v, err := pinned(ctx, o.version)
	if err != nil {
		return err
	}
	if o.ownerEmail == "" {
		if o.ownerEmail, err = noReply(ctx, ghapp.NewClient(), o.owner); err != nil {
			return fmt.Errorf("rumblestrip init: %w", err)
		}
	}
	// WHY: the settings deny a force push to origin's default branch by its
	// name.
	branch := strings.TrimPrefix(git.Base(ctx, ".", ""), "origin/")
	fs, err := initrepo.Files(initrepo.Options{Version: v, Owner: o.owner, OwnerEmail: o.ownerEmail, UpdatesBot: o.updatesBot, ClientID: o.clientID, Branch: branch})
	if err != nil {
		return err
	}
	r, err := initrepo.Write(".", fs)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, initReport(r))
	return err
}

func pinned(ctx context.Context, tag string) (initrepo.Version, error) {
	if tag == "" {
		tag = ownVersion()
	}
	if tag == "" {
		return initrepo.Version{}, errors.New("rumblestrip init: this rumblestrip was built from a checkout: name the release to pin with --version")
	}
	commit, err := gomod.Commit(ctx, pin.Module, tag)
	if err != nil {
		return initrepo.Version{}, fmt.Errorf("rumblestrip init: %w", err)
	}
	return initrepo.Version{Tag: tag, Commit: commit}, nil
}

// WHY: GitHub credits a commit to the account its address belongs to; the
// no-reply one, id+login@users.noreply.github.com, always does, whatever
// the owner made public.
func noReply(ctx context.Context, c ghapp.Client, login string) (string, error) {
	id, err := c.UserID(ctx, login)
	if err != nil {
		return "", fmt.Errorf("the owner's GitHub id: %w", err)
	}
	return ghapp.Identity{Login: login, ID: id}.Email(), nil
}

// WHY: go install and go run record the version they built; a checkout's
// build says (devel), and names no release to pin.
func ownVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Path == pin.Module && strings.HasPrefix(info.Main.Version, "v") {
		return info.Main.Version
	}
	return ""
}

func initReport(r initrepo.Report) string {
	var b strings.Builder
	for _, p := range r.Written {
		fmt.Fprintf(&b, "written: %s\n", p)
	}
	for _, p := range r.Same {
		fmt.Fprintf(&b, "already Rumblestrip's: %s\n", p)
	}
	for _, p := range r.Repinned {
		fmt.Fprintf(&b, "moved to Rumblestrip's pin, its only change: %s\n", p)
	}
	for _, p := range r.Updated {
		fmt.Fprintf(&b, "given what Rumblestrip needs in it, the rest kept: %s\n", p)
	}
	for _, p := range r.Kept {
		fmt.Fprintf(&b, "kept, it differs from Rumblestrip's: %s (delete it and run rumblestrip init again to take Rumblestrip's)\n", p)
	}
	for _, p := range r.Removed {
		fmt.Fprintf(&b, "removed, Rumblestrip no longer keeps it: %s\n", p)
	}
	if len(r.Held) > 0 {
		fmt.Fprintf(&b, "left as they are, and not written if missing: %s, as %s\n", strings.Join(r.Held, ", "), r.HeldBy)
	}
	return b.String()
}

func initGitHubCommand(out io.Writer) *cobra.Command {
	o := initrepo.GitHub{Merge: ghapp.App{ClientID: os.Getenv("RUMBLESTRIP_APP_CLIENT_ID"), Key: os.Getenv("RUMBLESTRIP_APP_KEY")}}
	cmd := leaf("github", "As the owner: the rulesets that make Rumblestrip's checks the arbiter, merged branches deleted, immutable releases, the App Rumblestrip merges as, the App Renovate runs as", func(cmd *cobra.Command) error {
		return initrepo.SetUpGitHub(cmd.Context(), out, o)
	})
	cmd.Flags().StringVar(&o.Repo, "repo", "", "the repository, OWNER/REPO (default: the one origin names)")
	cmd.Flags().StringVar(&o.Merge.ClientID, "client-id", o.Merge.ClientID, "the Client ID of the GitHub App Rumblestrip merges as (default: the one "+ghapp.RepoFile+" names; RUMBLESTRIP_APP_CLIENT_ID)")
	cmd.Flags().StringVar(&o.Merge.Key, "key", o.Merge.Key, "that App's private key file (default: the one this machine keeps for it; RUMBLESTRIP_APP_KEY)")
	updatesFlags(cmd, &o.Updates)
	return cmd
}
