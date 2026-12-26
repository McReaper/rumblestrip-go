package main

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/approved"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

func approvedCommand(out io.Writer) *cobra.Command {
	var pr approved.PullRequest
	cmd := leaf("approved", "Print the commit the owner's latest review of a pull request approves, nothing when it approves none (CI's)", func(cmd *cobra.Command) error {
		return runApproved(cmd, out, pr)
	})
	cmd.Flags().StringVar(&pr.Repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&pr.Number, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&pr.Owner, "owner", "", "the owner's GitHub login, whose reviews alone count")
	return cmd
}

// WHY: the commit goes to stdout, which CI reads. GitHub answers 5xx now
// and then.
func runApproved(cmd *cobra.Command, out io.Writer, pr approved.PullRequest) error {
	if pr.Repo == "" || pr.Number <= 0 || pr.Owner == "" {
		return fmt.Errorf("approved: name the pull request with --repo owner/name, --pr number and --owner login")
	}
	commit, err := approved.Commit(cmd.Context(), ghapi.Retrying{API: ghapi.GH{}}, pr)
	if err != nil || commit == "" {
		return err
	}
	if _, err := fmt.Fprintln(out, commit); err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	return nil
}
