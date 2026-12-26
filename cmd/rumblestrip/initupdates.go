package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/spf13/cobra"
)

// WHY: the owner's one updates App, installed on each app, is the App
// Renovate runs as there; each init command that needs it takes it the
// same way.
func updatesFlags(cmd *cobra.Command, o *appOptions) {
	o.clientID, o.key = os.Getenv("RENOVATE_APP_CLIENT_ID"), os.Getenv("RENOVATE_APP_KEY")
	flags := cmd.Flags()
	flags.StringVar(&o.clientID, "updates-client-id", o.clientID, "the Client ID of the updates App Renovate runs as (default: the one whose key this machine keeps; RENOVATE_APP_CLIENT_ID)")
	flags.StringVar(&o.key, "updates-key", o.key, "that App's private key file (default: the one this machine keeps for it; RENOVATE_APP_KEY)")
}

// WHY: the owner has one updates App, installed on each app: the one whose
// key this machine keeps is the one, unless the owner names another. Its
// keys go apart from the agent's App's, so neither is taken for the other.
func updatesApp(given appOptions) (*appOptions, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("the updates App's key: %w", err)
	}
	app := given
	if app.clientID == "" {
		if app.clientID, err = machineUpdatesApp(config); err != nil {
			return nil, err
		}
	}
	if app.key == "" {
		app.key = ghapp.UpdatesKey(config, app.clientID)
		if _, err := os.Stat(app.key); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("the key of the updates App %s isn't on this machine: put it at %s, or give it with --updates-key or RENOVATE_APP_KEY", app.clientID, app.key)
		}
	}
	return &app, nil
}

func machineUpdatesApp(config string) (string, error) {
	ids, err := ghapp.UpdatesApps(config)
	switch {
	case err != nil:
		return "", err
	case len(ids) == 0:
		return "", fmt.Errorf("this machine keeps no updates App's key, and Renovate keeps the repository current as that App: create it as docs/setup.md says, then put its key at %s, or give it with --updates-client-id and --updates-key", ghapp.UpdatesKey(config, "<its Client ID>"))
	case len(ids) > 1:
		return "", fmt.Errorf("this machine keeps the keys of several updates Apps, %s: name the one Renovate runs as here with --updates-client-id", strings.Join(ids, ", "))
	}
	return ids[0], nil
}

// WHY: the merge check takes the pull requests of the updates App's bot as
// updates, and knows it by its login, which the App's slug names.
func botOf(ctx context.Context, app *appOptions) (string, error) {
	jwt, err := app.jwt(ctx)
	if err != nil {
		return "", fmt.Errorf("rumblestrip init: the updates App: %w", err)
	}
	slug, err := ghapp.NewClient().Slug(ctx, jwt)
	if err != nil {
		return "", fmt.Errorf("rumblestrip init: the updates App: %w", err)
	}
	return slug + "[bot]", nil
}

func installedUpdatesApp(ctx context.Context, repo string, given appOptions) (initrepo.InstalledApp, error) {
	app, err := updatesApp(given)
	if err != nil {
		return initrepo.InstalledApp{}, fmt.Errorf("rumblestrip init github: %w", err)
	}
	return installed(ctx, repo, appCall{app, "Renovate runs as the updates App", "the updates App"})
}
