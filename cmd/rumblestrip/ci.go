package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

func ciCommand(out io.Writer) *cobra.Command {
	cmd := &cobra.Command{Use: "ci", Short: "Take the decisions an app's merge check takes on GitHub (CI's)", Args: cobra.NoArgs}
	cmd.AddCommand(ciGatesCommand(out), ciStackCommand(out))
	return cmd
}

func ciGatesCommand(out io.Writer) *cobra.Command {
	var c ci.Change
	cmd := required(leaf("gates", "Print the gates that judge a pull request, those the owner turned off, whether it is a bot's dependency update alone, and whether it changes the CI, as the step's outputs", func(cmd *cobra.Command) error {
		return runCIGates(cmd, out, c)
	}), "repo", "pr", "author", "head", "base")
	cmd.Flags().StringVar(&c.Repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&c.Number, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&c.Author, "author", "", "the login that opened it")
	cmd.Flags().StringVar(&c.UpdatesBot, "updates-bot", "", "the caller's updates bot, whose pull requests are dependency updates, besides Dependabot's and Renovate's")
	cmd.Flags().StringVar(&c.Head, "head", "", "the commit the run judges")
	cmd.Flags().StringVar(&c.Base, "base", "", "the commit of the branch it goes into, whose gates.json says which gates are off")
	return cmd
}

// WHY: the outputs go to stdout, which the step appends to GitHub's, and
// why a bot's pull request is more than its update to stderr, which the
// run's log shows. GitHub answers 5xx now and then.
func runCIGates(cmd *cobra.Command, out io.Writer, c ci.Change) error {
	p, err := ci.Planned(cmd.Context(), ghapi.Retrying{API: ghapi.GH{}}, c)
	if err != nil {
		return err
	}
	if p.Why != "" {
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "rumblestrip: not a dependency update alone: "+p.Why); err != nil {
			return fmt.Errorf("ci gates: %w", err)
		}
	}
	return outputs(out, output{"update", p.Update}, output{"gates", p.Gates}, output{"off", p.Off}, output{"ci", p.CI})
}

// WHY: a step's output, which GitHub reads as a name=value line.
type output struct {
	name  string
	value any
}

// WHY: a value is JSON, which holds no line break of its own.
func outputs(out io.Writer, values ...output) error {
	var b strings.Builder
	for _, v := range values {
		data, err := json.Marshal(v.value)
		if err != nil {
			return fmt.Errorf("ci: %w", err)
		}
		fmt.Fprintf(&b, "%s=%s\n", v.name, data)
	}
	if _, err := io.WriteString(out, b.String()); err != nil {
		return fmt.Errorf("ci: %w", err)
	}
	return nil
}

// WHY: CI's commands act on what their flags name: one left out, empty,
// or a number left at zero is the caller's mistake, said before any call
// to GitHub. A branch named 0 is a name.
func required(cmd *cobra.Command, names ...string) *cobra.Command {
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if missing := unnamed(cmd, names); len(missing) > 0 {
			return fmt.Errorf("%s: name %s", cmd.CommandPath(), strings.Join(missing, ", "))
		}
		return nil
	}
	return cmd
}

func unnamed(cmd *cobra.Command, names []string) []string {
	var missing []string
	for _, n := range names {
		if f := cmd.Flags().Lookup(n); f == nil || f.Value.String() == "" || (f.Value.String() == "0" && strings.HasPrefix(f.Value.Type(), "int")) {
			missing = append(missing, "--"+n)
		}
	}
	return missing
}

// WHY: where a step writes the run's summary, $GITHUB_STEP_SUMMARY.
func appendSummary(file, text string) (err error) {
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return fmt.Errorf("ci: the run's summary: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.OpenFile(filepath.Base(file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("ci: the run's summary: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err := io.WriteString(f, text); err != nil {
		return fmt.Errorf("ci: the run's summary: %w", err)
	}
	return nil
}

// WHY: what the stack step reads, and where it writes the run's summary.
type stackOptions struct {
	stacked ci.Stacked
	summary string
}

func ciStackCommand(out io.Writer) *cobra.Command {
	var o stackOptions
	cmd := required(leaf("stack", "Wait a minute for a pull request on another branch than the default one to be in a stack, and fail saying how to stack it if it isn't", func(cmd *cobra.Command) error {
		return runCIStack(cmd, out, o)
	}), "repo", "pr", "base", "head", "step-summary")
	cmd.Flags().StringVar(&o.stacked.Repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(&o.stacked.Number, "pr", 0, "the pull request's number")
	cmd.Flags().StringVar(&o.stacked.Base, "base", "", "the branch it goes into")
	cmd.Flags().StringVar(&o.stacked.Head, "head", "", "its own branch")
	cmd.Flags().StringVar(&o.summary, "step-summary", "", "the run's summary, where it says why it fails")
	cmd.Flags().DurationVar(&o.stacked.Wait, "wait", time.Minute, "how long to wait for the agent to stack it")
	return cmd
}

// WHY: a pull request in no stack fails the step with an annotation and a
// section of the run's summary; a failure to read it fails it as is.
func runCIStack(cmd *cobra.Command, out io.Writer, o stackOptions) error {
	s := o.stacked
	s.API = ghapi.Retrying{API: ghapi.GH{}}
	stack, err := s.Stack(cmd.Context())
	var none ci.NoStack
	if !errors.As(err, &none) {
		if err == nil {
			_, err = fmt.Fprintf(out, "in stack %d\n", stack)
		}
		return err
	}
	if _, err := fmt.Fprintf(out, "::error title=Not in a stack::%v\n", none); err != nil {
		return err
	}
	if err := appendSummary(o.summary, none.Section()); err != nil {
		return err
	}
	return errFindings
}
