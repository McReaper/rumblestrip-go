package initrepo

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// GitHub is what init sets up on GitHub: the repository, origin's when
// empty, the App Rumblestrip merges as, and the updates App Renovate runs
// as.
type GitHub struct {
	Repo    string
	Merge   ghapp.App
	Updates ghapp.App
}

// SetUpGitHub sets Rumblestrip's rules on the repository, and makes the
// Apps the ones its merge job and Renovate run as. out says each step.
//
// WHY: both Apps are checked before anything changes, so a repository is
// never left with Rumblestrip's rules and no App to merge or update as.
func SetUpGitHub(ctx context.Context, out io.Writer, g GitHub) error {
	apps, err := githubApps(ctx, g)
	if err != nil {
		return err
	}
	lines, err := Protect(ctx, GH{}, apps.merge.Repo)
	if err == nil {
		lines, err = giveApps(ctx, lines, apps)
	}
	for _, l := range lines {
		if _, werr := fmt.Fprintln(out, l); werr != nil {
			return errors.Join(err, werr)
		}
	}
	return err
}

type repoApps struct {
	merge, updates InstalledApp
	updatesKey     string
}

func githubApps(ctx context.Context, g GitHub) (repoApps, error) {
	var err error
	if g.Repo == "" {
		if g.Repo, err = git.OriginRepo(ctx, "."); err != nil {
			return repoApps{}, fmt.Errorf("rumblestrip init github: which repository: run it in its clone, or name it with --repo OWNER/REPO: %w", err)
		}
	}
	merge, err := installed(ctx, g.Repo, appCall{&g.Merge, "Rumblestrip merges as a GitHub App", "the App"})
	if err != nil {
		return repoApps{}, err
	}
	updates, err := installedUpdatesApp(ctx, g.Repo, g.Updates)
	return repoApps{merge, updates, g.Updates.Key}, err
}

func giveApps(ctx context.Context, lines []string, apps repoApps) ([]string, error) {
	more, err := GiveApp(ctx, GH{}, apps.merge)
	lines = append(lines, more...)
	if err != nil {
		return lines, err
	}
	more, err = GiveUpdatesApp(ctx, GH{}, apps.updates)
	if err == nil {
		more = append(more, keyReminder(apps.updatesKey))
	}
	return append(lines, more...), err
}

type appCall struct {
	app  *ghapp.App
	does string
	name string
}

func installed(ctx context.Context, repo string, c appCall) (InstalledApp, error) {
	jwt, err := c.app.JWT(ctx)
	if err != nil {
		return InstalledApp{}, fmt.Errorf("rumblestrip init github: %s: %w", c.does, err)
	}
	inst, err := ghapp.NewClient().RepoInstallation(ctx, jwt, repo)
	if err != nil {
		return InstalledApp{}, fmt.Errorf("rumblestrip init github: is %s installed on %s? %w", c.name, repo, err)
	}
	key, err := ghapp.KeyFile(c.app.Key)
	if err != nil {
		return InstalledApp{}, fmt.Errorf("rumblestrip init github: %w", err)
	}
	return InstalledApp{Repo: repo, ClientID: c.app.ClientID, Key: key, Installation: inst}, nil
}

// ProtectOncePushed sets up GitHub as SetUpGitHub does once Rumblestrip's
// files are on the default branch; until then, out says to push them.
//
// WHY: GitHub's rules take a change to the default branch only through a
// pull request: set before the owner pushes Rumblestrip's files, they
// would hold that push. init sets them once the workflow is there.
func ProtectOncePushed(ctx context.Context, out io.Writer, g GitHub) error {
	pushed, err := Pushed(ctx, GH{}, g.Repo)
	if err != nil {
		return err
	}
	if !pushed {
		_, err := io.WriteString(out, "\nCommit and push these files to the default branch, then run rumblestrip init again: it sets the rules GitHub enforces once they are there.\n")
		return err
	}
	if err := SetUpGitHub(ctx, out, g); err != nil {
		return err
	}
	_, err = io.WriteString(out, "\nRumblestrip is set up here. In Claude Code, run /rumblestrip:setup once, then ask for a feature.\n")
	return err
}
