package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/spf13/cobra"
)

func initAppCommand(out io.Writer) *cobra.Command {
	var o initrepo.NewApp
	cmd := leaf("app", "As the owner: create the agent's GitHub App from Rumblestrip's manifest, through your browser", func(cmd *cobra.Command) error {
		return runInitApp(cmd.Context(), out, o)
	})
	flags := cmd.Flags()
	flags.StringVar(&o.Name, "name", "", "the App's name, unique on GitHub")
	flags.StringVar(&o.Org, "org", "", "create it for this organization rather than your account")
	return cmd
}

func runInitApp(ctx context.Context, out io.Writer, o initrepo.NewApp) error {
	if o.Name == "" {
		return errors.New("rumblestrip init app: name the App with --name")
	}
	app, err := initrepo.CreateApp(ctx, out, o)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, `
Install it on the repositories the agent works in:
  https://github.com/apps/%s/installations/new

Then run rumblestrip init in each of them: it names the App in %s, and there
the agent's gh acts as it.
`, app.Slug, ghapp.RepoFile)
	return err
}

// WHY: the owner's one updates App, installed on each app, is the App
// Renovate runs as there; each init command that needs it takes it the
// same way.
func updatesFlags(cmd *cobra.Command, o *ghapp.App) {
	o.ClientID, o.Key = os.Getenv("RENOVATE_APP_CLIENT_ID"), os.Getenv("RENOVATE_APP_KEY")
	flags := cmd.Flags()
	flags.StringVar(&o.ClientID, "updates-client-id", o.ClientID, "the Client ID of the updates App Renovate runs as (RENOVATE_APP_CLIENT_ID)")
	flags.StringVar(&o.Key, "updates-key", o.Key, "that App's private key file, of which init keeps no copy (RENOVATE_APP_KEY)")
}
