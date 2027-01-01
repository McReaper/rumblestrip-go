package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/approved"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// WHY: the pull request, and where its approved commits' trees go, if
// anywhere.
type approvedOptions struct {
	pr          approved.PullRequest
	base, edits string
}

func approvedCommand(out io.Writer) *cobra.Command {
	var o approvedOptions
	cmd := leaf("approved", "Print the commits of a pull request the owner approved since they last requested changes, one a line (CI's)", func(cmd *cobra.Command) error {
		return runApproved(cmd, out, o)
	})
	cmd.Flags().StringVar(&o.pr.Repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&o.pr.Number, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&o.pr.Owner, "owner", "", "the owner's GitHub login, whose reviews alone count")
	cmd.Flags().StringVar(&o.base, "base", "", "the branch the pull request goes into, which each commit's edits are read against")
	cmd.Flags().StringVar(&o.edits, "edits", "", "write what each commit does to each file in this directory, as rumblestrip review --approved-edits reads it")
	return cmd
}

// WHY: the commits go to stdout, which CI reads, and the notices to
// stderr, which the run's log shows. GitHub answers 5xx now and then.
func runApproved(cmd *cobra.Command, out io.Writer, o approvedOptions) error {
	pr := o.pr
	if pr.Repo == "" || pr.Number <= 0 || pr.Owner == "" || o.edits != "" && o.base == "" {
		return fmt.Errorf("approved: name the pull request with --repo owner/name, --pr number and --owner login, and its base with --base for --edits")
	}
	api := ghapi.Retrying{API: ghapi.GH{}}
	commits, err := approved.Commits(cmd.Context(), api, pr)
	if err == nil && o.edits != "" {
		err = approved.Edits{API: api, Repo: pr.Repo, Base: o.base, Dir: o.edits, Notice: cmd.ErrOrStderr()}.Write(cmd.Context(), commits)
	}
	if err != nil || len(commits) == 0 {
		return err
	}
	if _, err := io.WriteString(out, strings.Join(commits, "\n")+"\n"); err != nil {
		return fmt.Errorf("approved: %w", err)
	}
	return nil
}
