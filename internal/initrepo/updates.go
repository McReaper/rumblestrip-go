package initrepo

import (
	"context"
	"errors"
	"fmt"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// UpdatesApp is the updates App the owner gives, which Renovate runs as.
//
// WHY: the updates App may write the workflows, and its signed commits
// take the merge check's short path for updates. Its key must stay out of
// the agent's reach, so init keeps no copy and looks in no default place:
// the owner gives it each time, then deletes it or keeps it off the
// machine.
func UpdatesApp(given ghapp.App) (*ghapp.App, error) {
	if given.ClientID == "" || given.Key == "" {
		return nil, errors.New("the updates App, which Renovate runs as: give its Client ID and private key file with --updates-client-id and --updates-key, or RENOVATE_APP_CLIENT_ID and RENOVATE_APP_KEY; init keeps no copy of the key")
	}
	app := given
	return &app, nil
}

// BotOf is the login of app's bot.
//
// WHY: the merge check takes the pull requests of the updates App's bot as
// updates, and knows it by its login, which the App's slug names.
func BotOf(ctx context.Context, app *ghapp.App) (string, error) {
	jwt, err := app.JWT(ctx)
	if err != nil {
		return "", fmt.Errorf("rumblestrip init: the updates App: %w", err)
	}
	slug, err := ghapp.NewClient().Slug(ctx, jwt)
	if err != nil {
		return "", fmt.Errorf("rumblestrip init: the updates App: %w", err)
	}
	return slug + "[bot]", nil
}

func installedUpdatesApp(ctx context.Context, repo string, given ghapp.App) (InstalledApp, error) {
	app, err := UpdatesApp(given)
	if err != nil {
		return InstalledApp{}, fmt.Errorf("rumblestrip init github: %w", err)
	}
	return installed(ctx, repo, appCall{app, "Renovate runs as the updates App", "the updates App"})
}

// WHY: nothing on the agent's machine keeps a file from the agent, so the
// key is safe only off it.
func keyReminder(key string) string {
	return "init kept no copy of the updates App's key: delete " + key + ", or keep it off this machine, in a password manager say"
}
