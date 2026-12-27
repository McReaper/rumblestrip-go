package main

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/launch"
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
	o.base = launch.Base(ctx, ".", o.base)
	items, err := loosened.List(ctx, ".", o.base)
	if err != nil {
		return err
	}
	text := loosened.Section(items)
	if !o.markdown {
		text = loosened.Lines(items, o.base, o.github)
	}
	if _, err := io.WriteString(out, text); err != nil {
		return fmt.Errorf("print the list: %w", err)
	}
	return nil
}
