package initrepo

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// Agent is how init finds the agent's App: the Client ID it was given, the
// owner whose account the App is for, and the App to create if none is
// found, named <owner>-agent unless New names it.
type Agent struct {
	ClientID string
	Owner    string
	New      NewApp
}

// AgentApp is the agent's App: the one given, the one the repository
// names, the one whose key the machine keeps, or else one it creates.
//
// WHY: one App acts in every repository of its owner: init creates it
// only when neither the repository nor the machine has one.
func AgentApp(ctx context.Context, out io.Writer, o Agent) (*ghapp.App, error) {
	id, err := appToName(ctx, o.ClientID)
	if err != nil {
		return nil, fmt.Errorf("rumblestrip init: %w", err)
	}
	if id == "" {
		if o.New.Name == "" {
			o.New.Name = o.Owner + "-agent"
		}
		created, err := CreateApp(ctx, out, o.New)
		if err != nil {
			return nil, err
		}
		id = created.ClientID
	}
	app := &ghapp.App{ClientID: id, Key: os.Getenv("RUMBLESTRIP_APP_KEY")}
	if err := app.Resolve(ctx); err != nil {
		return nil, fmt.Errorf("rumblestrip init: %w", err)
	}
	return app, nil
}

// Target is an App to install on a repository.
type Target struct {
	App  *ghapp.App
	Repo string
}

// AwaitInstallation returns once t's App is installed on its repository,
// or after a quarter of an hour. out gives the owner the page to install
// it from.
//
// WHY: GitHub installs an App on a repository only from the owner's
// browser: init gives the page, and waits until the installation is there.
func AwaitInstallation(ctx context.Context, out io.Writer, t Target) error {
	c := ghapp.NewClient()
	jwt, err := t.App.JWT(ctx)
	if err != nil {
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	if _, err := c.RepoInstallation(ctx, jwt, t.Repo); err == nil {
		return nil
	}
	slug, err := c.Slug(ctx, jwt)
	if err != nil {
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	if _, err := fmt.Fprintf(out, "Install the App %s on %s: https://github.com/apps/%s/installations/new\nWaiting for it.\n", slug, t.Repo, slug); err != nil {
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	return pollInstallation(ctx, c, t)
}

func pollInstallation(ctx context.Context, c ghapp.Client, t Target) error {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	deadline := time.After(15 * time.Minute)
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("rumblestrip init: %w", ctx.Err())
		case <-deadline:
			return fmt.Errorf("rumblestrip init: the App isn't installed on %s after a quarter of an hour: install it, then run rumblestrip init again", t.Repo)
		case <-tick.C:
		}
		jwt, err := t.App.JWT(ctx)
		if err != nil {
			return fmt.Errorf("rumblestrip init: %w", err)
		}
		if _, err := c.RepoInstallation(ctx, jwt, t.Repo); err == nil {
			return nil
		}
	}
}
