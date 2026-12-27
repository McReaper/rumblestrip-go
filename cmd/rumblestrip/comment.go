package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/comment"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

type commentOptions struct {
	repo   string
	pr     int
	status string
}

// WHY: rumblestrip review --post writes the comment; Check and Merge
// rewrite its status lines as the pull request moves on.
func commentCommand() *cobra.Command {
	var o commentOptions
	cmd := leaf("comment", "Rewrite the status lines of Rumblestrip's comment on a pull request (CI's)", func(cmd *cobra.Command) error {
		return runComment(cmd.Context(), o)
	})
	cmd.Flags().StringVar(&o.repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&o.pr, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&o.status, "status", "", "the status lines to write in the comment there is, if any")
	return cmd
}

// WHY: GitHub answers 5xx now and then, and a pull request's run shouldn't
// fail for it.
func runComment(ctx context.Context, o commentOptions) error {
	if o.repo == "" || o.pr <= 0 || o.status == "" {
		return fmt.Errorf("comment: name the pull request with --repo owner/name and --pr number, and the status lines with --status")
	}
	c := comment.Comment{API: ghapi.Retrying{API: ghapi.GH{}}, Repo: o.repo, Number: o.pr}
	return c.Restatus(ctx, o.status)
}
