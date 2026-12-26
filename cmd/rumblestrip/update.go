package main

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/update"
)

func updateCommand(out io.Writer) *cobra.Command {
	var pr update.PullRequest
	cmd := leaf("update", "Say whether a pull request is its updates bot's dependency update alone: true, or false and why (CI's)", func(cmd *cobra.Command) error {
		return runUpdate(cmd, out, pr)
	})
	cmd.Flags().StringVar(&pr.Repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&pr.Number, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&pr.Bot, "bot", "", "the updates bot that opened it, whose commits alone it may carry")
	cmd.Flags().StringVar(&pr.Head, "head", "", "the commit the run judges, which its branch must still end at")
	return cmd
}

// WHY: the verdict goes to stdout, which CI reads, and why it is false to
// stderr, which the run's log shows. GitHub answers 5xx now and then.
func runUpdate(cmd *cobra.Command, out io.Writer, pr update.PullRequest) error {
	if pr.Repo == "" || pr.Number <= 0 || pr.Bot == "" || pr.Head == "" {
		return fmt.Errorf("update: name the pull request with --repo owner/name, --pr number, --bot login and --head sha")
	}
	why, err := update.Check(cmd.Context(), ghapi.Retrying{API: ghapi.GH{}}, pr)
	if err != nil {
		return err
	}
	verdict := "true"
	if why != "" {
		verdict = "false"
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "rumblestrip: not a dependency update alone: "+why); err != nil {
			return fmt.Errorf("update: %w", err)
		}
	}
	if _, err := fmt.Fprintln(out, verdict); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}
