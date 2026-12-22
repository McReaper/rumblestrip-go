package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/comment"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

type commentOptions struct {
	repo   string
	pr     int
	sheet  string
	status string
}

func commentCommand(out io.Writer) *cobra.Command {
	var o commentOptions
	cmd := leaf("comment", "Post Rumblestrip's comment on a pull request, or rewrite its status lines (CI's)", func(cmd *cobra.Command) error {
		return runComment(cmd.Context(), out, o)
	})
	cmd.Flags().StringVar(&o.repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&o.pr, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&o.sheet, "sheet", "", "a file holding the review sheet to post, over the comment there is; its address is printed")
	cmd.Flags().StringVar(&o.status, "status", "", "the status lines to write in the comment there is, if any")
	cmd.MarkFlagsOneRequired("sheet", "status")
	cmd.MarkFlagsMutuallyExclusive("sheet", "status")
	return cmd
}

// WHY: GitHub answers 5xx now and then, and a pull request's run shouldn't
// fail for it.
func runComment(ctx context.Context, out io.Writer, o commentOptions) error {
	if o.repo == "" || o.pr <= 0 {
		return fmt.Errorf("comment: name the pull request with --repo owner/name and --pr number")
	}
	c := comment.Comment{API: ghapi.Retrying{API: ghapi.GH{}}, Repo: o.repo, Number: o.pr}
	if o.status != "" {
		return c.Restatus(ctx, o.status)
	}
	sheet, err := os.ReadFile(o.sheet)
	if err != nil {
		return fmt.Errorf("comment: %w", err)
	}
	url, err := c.Post(ctx, string(sheet))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, url)
	return err
}
