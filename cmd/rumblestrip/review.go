package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/comment"
	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
	"github.com/McReaper/rumblestrip-go/internal/version"
	"github.com/spf13/cobra"
)

type reviewOptions struct {
	base     string
	labels   bool
	asJSON   bool
	approval bool
	approved bool
	trees    string
	tools    string
	post     postOptions
}

// WHY: where CI posts the sheet: a pull request of a repository, at the
// commit the run judges, for its owner, and whether it is a bot's
// dependency update alone.
type postOptions struct {
	on     bool
	repo   string
	pr     int
	head   string
	owner  string
	update bool
}

func reviewCommand(out io.Writer) *cobra.Command {
	var o reviewOptions
	cmd := leaf("review", "Write the change's review sheet: what the owner reads instead of the diff", func(cmd *cobra.Command) error { return runReview(cmd.Context(), out, o) })
	cmd.Flags().StringVar(&o.base, "base", "", "the branch the change goes into (default origin's default branch)")
	cmd.Flags().BoolVar(&o.labels, "labels", false, "print Rumblestrip's labels instead, +name to add, -name to remove")
	cmd.Flags().BoolVar(&o.asJSON, "json", false, "print the sheet's items as JSON")
	cmd.Flags().BoolVar(&o.approval, "approval", false, "print where the owner's approval stands instead: none, waiting or approved")
	cmd.Flags().BoolVar(&o.approved, "approved", false, "the owner approved the change's latest commit")
	cmd.Flags().StringVar(&o.trees, "approved-trees", "", "a directory of the trees of commits the owner approved, each file named by its commit: what they approved stays approved")
	cmd.Flags().StringVar(&o.tools, "tools", "", "a file of the MCP tools the programs serve, as rumblestrip guard --list-tools wrote it where they could run: review then runs none of the change's code")
	cmd.Flags().BoolVar(&o.post.on, "post", false, "post the sheet on the pull request instead, with the labels and the owner's approval status, and print approval=<where it stands> (CI's)")
	cmd.Flags().StringVar(&o.post.repo, "repo", "", "with --post, the pull request's repository, owner/name")
	cmd.Flags().IntVar(&o.post.pr, "pr", 0, "with --post, the pull request's number")
	cmd.Flags().StringVar(&o.post.head, "head", "", "with --post, the commit the run judges, which the approval status is for")
	cmd.Flags().StringVar(&o.post.owner, "owner", "", "with --post, the owner's login, whom the status names")
	cmd.Flags().BoolVar(&o.post.update, "update", false, "with --post, the pull request is a bot's dependency update alone: it gets a comment only when something of the owner's waits, or waited")
	cmd.MarkFlagsMutuallyExclusive("labels", "json", "approval", "post")
	return cmd
}

func runReview(ctx context.Context, out io.Writer, o reviewOptions) error {
	if err := o.post.check(); err != nil {
		return err
	}
	s, err := buildSheet(ctx, o)
	if err != nil {
		return fmt.Errorf("review: %w", err)
	}
	switch {
	case o.post.on:
		return o.post.sheet(ctx, out, s)
	case o.labels:
		_, err = io.WriteString(out, labelLines(s.Labels()))
	case o.asJSON:
		err = json.NewEncoder(out).Encode(reviewRows(s))
	case o.approval:
		_, err = io.WriteString(out, string(s.State)+"\n")
	default:
		_, err = io.WriteString(out, s.Markdown(version.Release(ctx, ownBuild(), version.Offline)))
	}
	if err != nil {
		return fmt.Errorf("print the review sheet: %w", err)
	}
	return nil
}

func buildSheet(ctx context.Context, o reviewOptions) (review.Sheet, error) {
	dir, err := filepath.Abs(".")
	if err != nil {
		return review.Sheet{}, err
	}
	trees, err := guard.ReadTrees(o.trees)
	if err != nil {
		return review.Sheet{}, err
	}
	o.base = launch.Base(ctx, dir, o.base)
	s, err := review.Build(ctx, guard.Change{Dir: dir, Base: o.base, ToolsFile: o.tools})
	if err != nil {
		return review.Sheet{}, err
	}
	return s.Approve(ctx, guard.Approval{Dir: dir, Base: o.base, Head: o.approved, Trees: trees})
}

func (o postOptions) check() error {
	if o.on && (o.repo == "" || o.pr <= 0 || o.head == "" || o.owner == "") {
		return fmt.Errorf("review: --post names the pull request with --repo owner/name, --pr number, --head sha and --owner login")
	}
	return nil
}

// WHY: the approval goes to stdout, which the step appends to GitHub's
// outputs. GitHub answers 5xx now and then.
func (o postOptions) sheet(ctx context.Context, out io.Writer, s review.Sheet) error {
	c := comment.Comment{API: ghapi.Retrying{API: ghapi.GH{}}, Repo: o.repo, Number: o.pr}
	err := c.PostSheet(ctx, comment.Sheet{
		Markdown: s.Markdown(version.Release(ctx, ownBuild(), version.Offline)), Labels: s.Labels(),
		Approval: s.State, Head: o.head, Owner: o.owner, Update: o.update,
	})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "approval=%s\n", s.State); err != nil {
		return fmt.Errorf("review: %w", err)
	}
	return nil
}

func labelLines(labels map[string]bool) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		sign := "-"
		if labels[name] {
			sign = "+"
		}
		b.WriteString(sign + name + "\n")
	}
	return b.String()
}

type reviewRow struct {
	Section string `json:"section"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
}

func reviewRows(s review.Sheet) []reviewRow {
	rows := []reviewRow{}
	add := func(section string, items []review.Item) {
		for _, it := range items {
			rows = append(rows, reviewRow{Section: section, File: it.File, Line: it.Line, Text: it.Text})
		}
	}
	for _, c := range s.Spec {
		rows = append(rows, reviewRow{Section: "spec-" + string(c.Kind), File: c.File, Line: c.Line, Text: c.Name})
	}
	add("approval", s.Approval)
	add("information", s.Info)
	return rows
}
