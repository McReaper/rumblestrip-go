package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

func ciCommand(out io.Writer) *cobra.Command {
	cmd := &cobra.Command{Use: "ci", Short: "Take the decisions an app's merge check takes on GitHub (CI's)", Args: cobra.NoArgs}
	cmd.AddCommand(ciGatesCommand(out))
	return cmd
}

func ciGatesCommand(out io.Writer) *cobra.Command {
	var c ci.Change
	cmd := leaf("gates", "Print the gates that judge a pull request, those the owner turned off, whether it is a bot's dependency update alone, and whether it changes the CI, as the step's outputs", func(cmd *cobra.Command) error {
		return runCIGates(cmd, out, c)
	})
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
	if c.Repo == "" || c.Number <= 0 || c.Author == "" || c.Head == "" || c.Base == "" {
		return fmt.Errorf("ci gates: name the pull request with --repo owner/name, --pr number, --author login, --head sha and --base sha")
	}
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
