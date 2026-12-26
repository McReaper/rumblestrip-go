package main

import (
	"context"
	"errors"
	"fmt"
	"os"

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
	flags.StringVar(&o.clientID, "updates-client-id", o.clientID, "the Client ID of the updates App Renovate runs as (RENOVATE_APP_CLIENT_ID)")
	flags.StringVar(&o.key, "updates-key", o.key, "that App's private key file, of which init keeps no copy (RENOVATE_APP_KEY)")
}

// WHY: the updates App may write the workflows, and its signed commits
// take the merge check's short path for updates. Its key must stay out of
// the agent's reach, so init keeps no copy and looks in no default place:
// the owner gives it each time, then deletes it or keeps it away.
func updatesApp(given appOptions) (*appOptions, error) {
	if given.clientID == "" || given.key == "" {
		return nil, errors.New("the updates App, which Renovate runs as: give its Client ID and private key file with --updates-client-id and --updates-key, or RENOVATE_APP_CLIENT_ID and RENOVATE_APP_KEY; init keeps no copy of the key")
	}
	app := given
	return &app, nil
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

// WHY: the owner may keep the key for the next app; the agent's hooks and
// settings refuse it a read of that one folder.
func keyReminder(key string) string {
	return "init kept no copy of the updates App's key: delete " + key + ", or keep it in rumblestrip-go/updates/ in your configuration directory, which the agent may not read"
}
