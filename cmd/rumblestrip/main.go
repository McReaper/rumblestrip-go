// Command rumblestrip runs Rumblestrip's checks on a repository.
//
//	rumblestrip guard [--base <branch>] [--json]
//	rumblestrip check [--base <branch>] [--only id,...] [--title "..."] [--pull-request] [--github]
//	rumblestrip sweep [--json]
//	rumblestrip mutate [--base <branch>] [--min 0.8]
//	rumblestrip review [--base <branch>] [--approved] [--approved-trees dir] [--labels | --json | --approval | --post --repo <owner/repo> --pr <number> --head <sha> --owner <login> [--update]]
//	rumblestrip spec [--base <branch>] [--json]
//	rumblestrip loosened [--base <branch>] [--github | --markdown]
//	rumblestrip update --repo <owner/repo> --pr <number> --bot <login> --head <sha>
//	rumblestrip approved --repo <owner/repo> --pr <number> --owner <login> [--trees dir]
//	rumblestrip ci gates --repo <owner/repo> --pr <number> --author <login> [--updates-bot <login>] --head <sha> --base <sha>
//	rumblestrip ci stack --repo <owner/repo> --pr <number> --base <branch> --head <branch> [--wait 1m] --step-summary <file>
//	rumblestrip ci verdict --repo <owner/repo> --pr <number> --run <id> --base <branch> --default <branch> --needs <results> [--approval <state>] [--changes-ci true] [--has-app false] [--off <json>] --summary <dir> --step-summary <file>
//	rumblestrip ci merge --repo <owner/repo> --pr <number> --head <sha> --default <branch> --owner <login> --release <release>
//	rumblestrip secrets
//	rumblestrip version
//	rumblestrip init [--owner <login>] [--version <tag>] [--client-id <id>] [--app-name <name>] [--updates-client-id <id>]; rumblestrip init app --name <name>; rumblestrip init github [--repo <owner/repo>] [--updates-client-id <id>]
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/spf13/cobra"
)

var errFindings = errors.New("the change breaks Rumblestrip's rules")

func main() {
	err := root(os.Stdout).ExecuteContext(context.Background())
	if code, ok := errors.AsType[exitCode](err); ok {
		os.Exit(int(code))
	}
	if err != nil {
		if !errors.Is(err, errFindings) {
			fmt.Fprintln(os.Stderr, "rumblestrip:", err)
		}
		os.Exit(1)
	}
}

func root(out io.Writer) *cobra.Command {
	r := &cobra.Command{Use: "rumblestrip", Short: "Rumblestrip's checks: the rails AI-written Go stays on", SilenceUsage: true, SilenceErrors: true}
	r.AddCommand(checkCommand(out), guardCommand(out), sweepCommand(out), docsCommand(out), mutateCommand(out), reviewCommand(out), commentCommand(), updateCommand(out), approvedCommand(out), ciCommand(out), doctorCommand(out), appCommand(out), hookCommand(), specCommand(out), loosenedCommand(out), secretsCommand(out), initCommand(out), pluginCommand(out), versionCommand(out))
	return r
}

type guardOptions struct {
	base   string
	asJSON bool
	tools  bool
}

func guardCommand(out io.Writer) *cobra.Command {
	var o guardOptions
	cmd := leaf("guard", "Check a change for bypasses, protected files and size", func(cmd *cobra.Command) error { return runGuard(cmd.Context(), out, o) })
	flags := cmd.Flags()
	flags.StringVar(&o.base, "base", "", "the branch the change goes into (default origin's default branch)")
	flags.BoolVar(&o.asJSON, "json", false, "print the findings as JSON")
	flags.BoolVar(&o.tools, "list-tools", false, "print instead the MCP tools the programs serve at the base and the head, as JSON, for rumblestrip review --tools: it runs the change's programs")
	return cmd
}

// WHY: in Rumblestrip's image, the plugin's launcher names origin's
// default branch, as git on the host reads it, with the user's
// credentials, which git in the image lacks to ask a private origin.
func named(base string) string { return cmp.Or(base, os.Getenv(launch.DefaultBranchEnv)) }

func baseOf(ctx context.Context, dir, base string) string {
	return git.Base(ctx, dir, named(base))
}

func runGuard(ctx context.Context, out io.Writer, o guardOptions) error {
	o.base = baseOf(ctx, ".", o.base)
	if o.tools {
		lists, err := guard.ListTools(ctx, ".", o.base)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(lists)
	}
	d, findings, err := guard.Run(ctx, guard.Change{Dir: ".", Base: o.base})
	if err != nil {
		return err
	}
	if o.asJSON {
		err = writeJSON(out, findings, guard.NeedsApproval)
	} else {
		err = o.report(out, findings, len(d.Files))
	}
	if err != nil {
		return err
	}
	if len(guard.Blocking(findings, false)) > 0 {
		return errFindings
	}
	return nil
}

func (o guardOptions) report(out io.Writer, findings []guard.Finding, files int) error {
	var broken, approval, info []guard.Finding
	for _, f := range findings {
		switch {
		case guard.NeedsApproval(f):
			approval = append(approval, f)
		case guard.Informs(f):
			info = append(info, f)
		default:
			broken = append(broken, f)
		}
	}
	var b strings.Builder
	section(&b, "Blocking: fix these", broken)
	section(&b, "Needs the owner's approval before merge (CI holds the change until then)", approval)
	section(&b, "For the owner to read on the review sheet, with nothing to approve", info)
	fmt.Fprintf(&b, "rumblestrip guard: %d files changed since %s (commits, edits and new files): %d blocking, %d for the owner to approve\n",
		files, o.base, len(broken), len(approval))
	if _, err := io.WriteString(out, b.String()); err != nil {
		return fmt.Errorf("print findings: %w", err)
	}
	return nil
}

func section(b *strings.Builder, title string, fs []guard.Finding) {
	if len(fs) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", title)
	for _, f := range fs {
		fmt.Fprintf(b, "  %s\n", f)
	}
}

// WHY: every command's --json lists its findings alike; the guard's say
// too whether each waits for the owner, which approval tells.
func writeJSON(out io.Writer, findings []finding.Finding, approval func(finding.Finding) bool) error {
	type row struct {
		Rule          string `json:"rule"`
		File          string `json:"file"`
		Line          int    `json:"line"`
		Message       string `json:"message"`
		NeedsApproval *bool  `json:"needs_approval,omitempty"`
	}
	rows := make([]row, 0, len(findings))
	for _, f := range findings {
		r := row{Rule: f.Rule, File: f.File, Line: f.Line, Message: f.Message()}
		if approval != nil {
			needs := approval(f)
			r.NeedsApproval = &needs
		}
		rows = append(rows, r)
	}
	if err := json.NewEncoder(out).Encode(rows); err != nil {
		return fmt.Errorf("print findings: %w", err)
	}
	return nil
}

// WHY: every rumblestrip command takes flags and no argument; one helper builds them.
func leaf(use, short string, run func(*cobra.Command) error) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return run(cmd) }}
}

// WHY: the few commands that name what they act on take one name or more.
func leafOn(use, short string, run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: cobra.MinimumNArgs(1), RunE: run}
}
