package main

import (
	"fmt"
	"io"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/spf13/cobra"
)

func appCommand(out io.Writer) *cobra.Command {
	o := ghapp.EnvApp()
	app := &cobra.Command{Use: "app", Short: "Act as the agent's GitHub App"}
	app.PersistentFlags().StringVar(&o.ClientID, "client-id", o.ClientID, "the app's Client ID (RUMBLESTRIP_APP_CLIENT_ID)")
	app.PersistentFlags().StringVar(&o.Key, "key", o.Key, "the app's private key file (RUMBLESTRIP_APP_KEY)")
	app.AddCommand(installationsCommand(o, out), execCommand(o), envCommand(o, out))
	return app
}

func installationsCommand(o *ghapp.App, out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "installations",
		Short: "List where the app is installed",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			jwt, err := o.JWT(cmd.Context())
			if err != nil {
				return err
			}
			list, err := ghapp.NewClient().Installations(cmd.Context(), jwt)
			if err != nil {
				return err
			}
			for _, i := range list {
				if _, err := fmt.Fprintf(out, "%d\t%s\t%s\n", i.ID, i.Account.Login, i.RepositorySelection); err != nil {
					return fmt.Errorf("print installations: %w", err)
				}
			}
			return nil
		},
	}
}

func execCommand(o *ghapp.App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exec -- command [args...]",
		Short: "Run a command as the app: gh and git push with its token, commits by its bot",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, argv []string) error {
			b, err := o.RepoBot(cmd.Context())
			if err != nil {
				return err
			}
			return ghapp.Exec(cmd.Context(), argv, b)
		},
	}
	cmd.Flags().Int64Var(&o.Installation, "installation", o.Installation, "the installation's id (RUMBLESTRIP_APP_INSTALLATION)")
	return cmd
}

func envCommand(o *ghapp.App, out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "env",
		Short: "Print, as shell, what has a command act as the App here: the plugin reads it before each of the agent's",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := o.RepoBot(cmd.Context())
			if err != nil {
				return err
			}
			if _, err := io.WriteString(out, ghapp.Exports(ghapp.Env(nil, b.Token, b.Identity))); err != nil {
				return fmt.Errorf("print the environment: %w", err)
			}
			return nil
		},
	}
}
