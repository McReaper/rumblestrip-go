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
	"github.com/McReaper/rumblestrip-go/internal/comment"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

func ciCommand(out io.Writer) *cobra.Command {
	cmd := &cobra.Command{Use: "ci", Short: "Take the decisions an app's merge check takes on GitHub (CI's)", Args: cobra.NoArgs}
	cmd.AddCommand(ciGatesCommand(out), ciStackCommand(out), ciVerdictCommand(out), ciMergeCommand(out))
	return cmd
}

func ciGatesCommand(out io.Writer) *cobra.Command {
	var c ci.Change
	cmd := required(leaf("gates", "Print the gates that judge a pull request, those the owner turned off, whether it is a bot's dependency update alone, and whether it changes the CI, as the step's outputs", func(cmd *cobra.Command) error {
		return runCIGates(cmd, out, c)
	}), "repo", "pr", "author", "head", "base")
	pullRequestFlags(cmd, &c.Repo, &c.Number)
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

// WHY: every CI command acts on a pull request, which two flags name.
func pullRequestFlags(cmd *cobra.Command, repo *string, number *int) {
	cmd.Flags().StringVar(repo, "repo", "", "the pull request's repository, owner/name")
	cmd.Flags().IntVar(number, "pr", 0, "the pull request's number")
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
	pullRequestFlags(cmd, &o.stacked.Repo, &o.stacked.Number)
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

// WHY: what Check reads, as the step's env gives it: a job before it that
// failed gives no outputs, so an empty one reads as false, or none.
type verdictOptions struct {
	run                             ci.Run
	needs, approval, changesCI, off string
	hasApp, stepSummary             string
}

func ciVerdictCommand(out io.Writer) *cobra.Command {
	var o verdictOptions
	cmd := required(leaf("verdict", "Say whether every gate of a pull request's run passed and what comes next: the comment's status line, the run's summary, and the exit code", func(cmd *cobra.Command) error {
		return runCIVerdict(cmd, out, o)
	}), "repo", "pr", "run", "needs", "step-summary")
	f := cmd.Flags()
	pullRequestFlags(cmd, &o.run.Repo, &o.run.Number)
	f.Int64Var(&o.run.ID, "run", 0, "the run's ID")
	f.StringVar(&o.run.Base, "base", "", "the branch the pull request goes into")
	f.StringVar(&o.run.Default, "default", "", "the repository's default branch")
	f.StringVar(&o.run.Summary, "summary", "", "the directory where each gate left its row of the summary, and its section when it failed")
	f.StringVar(&o.needs, "needs", "", "the results of the jobs Check needs, space-separated")
	f.StringVar(&o.approval, "approval", "", "where the owner's approval stands: none, waiting or approved")
	f.StringVar(&o.changesCI, "changes-ci", "", "true when the pull request changes the CI")
	f.StringVar(&o.hasApp, "has-app", "", "false when the repository gives no App to merge as")
	f.StringVar(&o.off, "off", "", "the gates the owner turned off, as the version job gives them")
	f.StringVar(&o.stepSummary, "step-summary", "", "the run's summary, which it writes")
	return cmd
}

// WHY: the summary is written and the comment's status rewritten before
// the exit code says whether a gate failed. GitHub answers 5xx now and
// then.
func runCIVerdict(cmd *cobra.Command, out io.Writer, o verdictOptions) error {
	r := o.run
	r.Needs, r.Approval = strings.Fields(o.needs), review.State(o.approval)
	r.ChangesCI, r.HasApp = o.changesCI == "true", o.hasApp != "false"
	if o.off != "" {
		if err := json.Unmarshal([]byte(o.off), &r.Off); err != nil {
			return fmt.Errorf("ci verdict: --off: %w", err)
		}
	}
	api := ghapi.Retrying{API: ghapi.GH{}}
	v, err := ci.Judge(cmd.Context(), api, r)
	if err == nil {
		err = appendSummary(o.stepSummary, v.Summary)
	}
	if err == nil {
		err = comment.Comment{API: api, Repo: r.Repo, Number: r.Number}.Restatus(cmd.Context(), v.Status)
	}
	if err != nil || v.Failed == "" {
		return err
	}
	if _, err := fmt.Fprintln(out, v.Failed); err != nil {
		return err
	}
	return errFindings
}

func ciMergeCommand(out io.Writer) *cobra.Command {
	var m ci.Merge
	cmd := required(leaf("merge", "Merge a pull request through GitHub's asynchronous merge, and say in the comment where it went", func(cmd *cobra.Command) error {
		return runCIMerge(cmd, out, m)
	}), "repo", "pr", "head", "default", "owner")
	pullRequestFlags(cmd, &m.Repo, &m.Number)
	f := cmd.Flags()
	f.StringVar(&m.Head, "head", "", "the commit the run judged, which the merge must be of")
	f.StringVar(&m.Default, "default", "", "the repository's default branch, which it goes into")
	f.StringVar(&m.Owner, "owner", "", "the owner's login, the merge commit's co-author")
	f.StringVar(&m.Release, "release", "", "the Rumblestrip that merges it, which the merge commit names")
	return cmd
}

// WHY: the comment's status line says where the merge went, and so does
// the log; a merge GitHub didn't make fails the step with an annotation.
// GitHub answers 5xx now and then.
func runCIMerge(cmd *cobra.Command, out io.Writer, m ci.Merge) error {
	api := ghapi.Retrying{API: ghapi.GH{}}
	m.API = api
	merged, err := m.Land(cmd.Context())
	var refused ci.Refusal
	switch {
	case errors.As(err, &refused):
		merged.Status = refused.Status
		_, err = fmt.Fprintf(out, "::error title=%s::%s\n", refused.Title, refused.Detail)
	case err == nil:
		_, err = fmt.Fprintln(out, merged.Log)
	}
	if err == nil && merged.Status != "" {
		err = comment.Comment{API: api, Repo: m.Repo, Number: m.Number}.Restatus(cmd.Context(), merged.Status)
	}
	if err == nil && merged.Status != "" {
		_, err = fmt.Fprintln(out, merged.Status)
	}
	if err == nil && refused.Status != "" {
		return errFindings
	}
	return err
}
