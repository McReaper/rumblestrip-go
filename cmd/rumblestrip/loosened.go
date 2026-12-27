package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/loosened"
)

type loosenedOptions struct {
	base     string
	github   bool
	markdown bool
}

func loosenedCommand(out io.Writer) *cobra.Command {
	var o loosenedOptions
	cmd := leaf("loosened", "List what a change to Rumblestrip loosens in what judges every app, for its owner, without failing (Rumblestrip's CI)", func(cmd *cobra.Command) error {
		return runLoosened(cmd.Context(), out, o)
	})
	cmd.Flags().StringVar(&o.base, "base", "", "the branch the change goes into (default origin's default branch)")
	cmd.Flags().BoolVar(&o.github, "github", false, "also leave each as a notice on the run (GitHub Actions)")
	cmd.Flags().BoolVar(&o.markdown, "markdown", false, "print the list in Markdown alone, for the run's summary")
	return cmd
}

// WHY: what it lists fails nothing (ADR 12): only a change it can't read
// does.
func runLoosened(ctx context.Context, out io.Writer, o loosenedOptions) error {
	o.base = baseOf(ctx, ".", o.base)
	items, err := loosened.List(ctx, ".", o.base)
	if err != nil {
		return err
	}
	text := loosenedSection(items)
	if !o.markdown {
		text = loosenedLines(items, o)
	}
	if _, err := io.WriteString(out, text); err != nil {
		return fmt.Errorf("print the list: %w", err)
	}
	return nil
}

func loosenedLines(items []string, o loosenedOptions) string {
	var b strings.Builder
	for _, item := range items {
		if o.github {
			b.WriteString("::notice title=For the owner to read::" + escapeData(item) + "\n")
		}
		b.WriteString("  " + item + "\n")
	}
	fmt.Fprintf(&b, "rumblestrip loosened: %s since %s, for the owner to read before merging\n", count(len(items), "thing loosened", "things loosened"), o.base)
	return b.String()
}

func loosenedSection(items []string) string {
	const title = "### What the change loosens\n\n"
	if len(items) == 0 {
		return title + "The change removes or loosens no case or want, turns no check off, and leaves `ci.yml` as it was.\n\n"
	}
	var b strings.Builder
	b.WriteString(title + "Each of these may loosen what judges every app. None fails the check, since Rumblestrip's own changes move and rewrite wants. Read them before merging.\n\n")
	for _, item := range items {
		b.WriteString("- " + item + "\n")
	}
	return b.String() + "\n"
}
