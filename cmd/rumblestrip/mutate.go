package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/McReaper/rumblestrip-go/internal/mutate"
	"github.com/spf13/cobra"
)

var errScoreRange = errors.New("--min is a share, from 0 to 1")

type mutateOptions struct {
	base    string
	min     float64
	github  bool
	summary string
}

func mutateCommand(out io.Writer) *cobra.Command {
	var o mutateOptions
	cmd := leaf("mutate", "Mutate the lines a change touched; fail when the tests kill too few mutants", func(cmd *cobra.Command) error { return runMutate(cmd.Context(), out, o) })
	cmd.Flags().StringVar(&o.base, "base", "", "the branch the change goes into (default origin's default branch)")
	cmd.Flags().Float64Var(&o.min, "min", 0.8, "the share of the mutants the tests must kill")
	cmd.Flags().BoolVar(&o.github, "github", false, "also annotate the lines whose mutants lived (GitHub Actions)")
	cmd.Flags().StringVar(&o.summary, "summary", "", "with --github, leave the check's row of the run's summary in this directory, and its section when it fails")
	return cmd
}

func runMutate(ctx context.Context, out io.Writer, o mutateOptions) error {
	if o.min < 0 || o.min > 1 {
		return errScoreRange
	}
	dir, err := filepath.Abs(".")
	if err != nil {
		return fmt.Errorf("mutate: %w", err)
	}
	o.base = launch.Base(ctx, dir, o.base)
	r, err := mutate.Run(ctx, dir, o.base)
	if err != nil {
		return fmt.Errorf("mutate: %w", err)
	}
	if o.github {
		if err := check.ReportGitHub(out, o.summary, []check.Result{r.Result(o.min)}); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(out, r.Log(o.base, o.min)); err != nil {
		return fmt.Errorf("print the mutants: %w", err)
	}
	if r.Score < o.min {
		return errFindings
	}
	return nil
}
