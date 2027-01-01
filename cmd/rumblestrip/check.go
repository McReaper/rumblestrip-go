package main

import (
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/spf13/cobra"
)

func checkCommand(out io.Writer) *cobra.Command {
	r := checkRun{o: checkDefaults()}
	o := &r.o
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Run every gate of Rumblestrip on the module: the same command on your machine and in CI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCheck(cmd, out, r)
		},
	}
	cmd.Flags().StringVar(&o.Base, "base", "", "the branch the change goes into, for the guard (default origin's default branch)")
	cmd.Flags().BoolVar(&o.Race, "race", o.Race, "run the tests with the race detector (needs cgo)")
	cmd.Flags().StringVar(&o.Title, "title", "", "the pull request's title, to check it too (CI)")
	cmd.Flags().BoolVar(&o.PullRequest, "pull-request", false, "--base is the pull request's own: judge it as a pull request too, on the lines it changes (CI)")
	cmd.Flags().StringSliceVar(&o.Only, "only", nil, "run only these gates, by ID (CI runs each in its own job)")
	cmd.Flags().BoolVar(&r.github, "github", false, "also annotate the findings' lines (GitHub Actions)")
	cmd.Flags().StringVar(&r.summary, "summary", "", "with --github, leave each gate's row of the run's summary in this directory, and its section when it fails")
	cmd.Flags().BoolVar(&r.list, "list", false, "list the gates by ID and title, as --only and "+check.OffFile+" name them, and run none")
	return cmd
}

// WHY: the hook before a push judges as rumblestrip check does with no
// flag, so a push the agent's own check passed goes through.
func checkDefaults() check.Options {
	return check.Options{Race: runtime.GOOS == "linux", VulnDB: vulnDB}
}

// WHY: --github changes how the results are written, not what is checked.
type checkRun struct {
	o       check.Options
	github  bool
	summary string
	list    bool
}

func runCheck(cmd *cobra.Command, out io.Writer, r checkRun) error {
	dir, err := filepath.Abs(".")
	if err != nil {
		return fmt.Errorf("check: %w", err)
	}
	r.o.Dir = dir
	if r.list {
		return listGates(out, r.o)
	}
	r.o.Base = launch.Base(cmd.Context(), dir, r.o.Base)
	r.o.Lines = r.o.PullRequest
	results, err := check.Run(cmd.Context(), r.o)
	if err != nil {
		return err
	}
	if r.github {
		if err := check.ReportGitHub(out, r.summary, results); err != nil {
			return err
		}
	}
	return reportCheck(out, results)
}

func listGates(out io.Writer, o check.Options) error {
	var b strings.Builder
	for _, g := range check.Gates(o) {
		fmt.Fprintf(&b, "%s\t%s\n", g.ID, g.Title)
	}
	_, err := io.WriteString(out, b.String())
	return err
}

func reportCheck(out io.Writer, results []check.Result) error {
	log, failing := check.Log(results)
	if _, err := io.WriteString(out, log); err != nil {
		return fmt.Errorf("print the check: %w", err)
	}
	if len(failing) > 0 {
		return errFindings
	}
	return nil
}
