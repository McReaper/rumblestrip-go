package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/gitleaks"
	"github.com/McReaper/rumblestrip-go/internal/pretool"
	"github.com/McReaper/rumblestrip-go/internal/staledocs"
	"github.com/spf13/cobra"
)

// WHY: the process exits with this code, not 1: Claude Code reads a
// hook's code 2 as "refuse the tool call, and show my stderr to Claude".
type exitCode int

func (c exitCode) Error() string { return fmt.Sprintf("exit %d", int(c)) }

type hookInput struct {
	Cwd       string `json:"cwd"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Command      string `json:"command"`
	} `json:"tool_input"`
	unresolved error
}

// WHY: in Rumblestrip's image, the plugin's launcher mounts the repository
// at RUMBLESTRIP_ROOT, while Claude Code still gives the hook the host's
// paths, under RUMBLESTRIP_HOST_ROOT. A path the image can't follow is
// left out, and the edit through it refused (see preToolHook).
func readHookInput(in io.Reader) (hookInput, error) {
	var h hookInput
	if err := json.NewDecoder(in).Decode(&h); err != nil {
		return h, fmt.Errorf("read the hook's input: %w", err)
	}
	host, root := os.Getenv("RUMBLESTRIP_HOST_ROOT"), os.Getenv("RUMBLESTRIP_ROOT")
	if host == "" || root == "" {
		return h, nil
	}
	m := pretool.Host{Root: host, Image: root}
	file, ferr := m.Path(h.Cwd, h.ToolInput.FilePath)
	notebook, nerr := m.Path(h.Cwd, h.ToolInput.NotebookPath)
	cwd, cerr := m.Path("", h.Cwd)
	h.ToolInput.FilePath, h.ToolInput.NotebookPath, h.unresolved = file, notebook, errors.Join(ferr, nerr, cerr)
	if cerr == nil {
		h.Cwd = cwd
	}
	return h, nil
}

func hookCommand() *cobra.Command {
	hook := &cobra.Command{Use: "hook", Short: "Claude Code hooks: a gesture refused before it runs, feedback after each edit, the full check before a push"}
	hook.AddCommand(&cobra.Command{
		Use:   "session-start",
		Short: "Tell the agent which docs its change must reread; quiet when none",
		Args:  cobra.NoArgs,
		RunE:  sessionStartHook,
	}, &cobra.Command{
		Use:   "post-edit",
		Short: "Lint the package of the Go file just edited; findings go back to the agent",
		Args:  cobra.NoArgs,
		RunE:  postEditHook,
	}, &cobra.Command{
		Use:   "pre-tool",
		Short: "Refuse a command or an edit that reaches past Rumblestrip (merging, pushing to the default branch, a force push, skipping hooks, editing CI or settings), and a push the check fails",
		Args:  cobra.NoArgs,
		RunE:  preToolHook,
	})
	return hook
}

// WHY: what a SessionStart hook prints goes into the agent's context.
func sessionStartHook(cmd *cobra.Command, _ []string) error {
	h, err := readHookInput(cmd.InOrStdin())
	if err != nil || h.Cwd == "" {
		h.Cwd = "."
	}
	docs := docsOwed(cmd.Context(), h.Cwd)
	if len(docs) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("Rumblestrip: a change to the code here rereads these docs, the oldest first:\n")
	for _, d := range docs {
		b.WriteString("- " + d.Path + " " + d.Since() + "\n")
	}
	b.WriteString("Once your change touches the code, reread each against it, fix what no longer holds, then run rumblestrip docs reread <doc>. The Docs check holds such a change until then; a change with no code owes nothing.\n")
	if _, err := io.WriteString(cmd.OutOrStdout(), b.String()); err != nil {
		return fmt.Errorf("write the docs to reread: %w", err)
	}
	return nil
}

// WHY: a session must start whatever git says, so a failure owes nothing
// here: the Docs gate tells the agent again before it pushes. At the start
// nothing has changed yet, so the docs come as what a change to the code
// will owe.
func docsOwed(ctx context.Context, dir string) []staledocs.Doc {
	r, err := staledocs.Status(ctx, dir, baseOf(ctx, dir, ""))
	if err != nil {
		return nil
	}
	owed := r.Owed()
	return owed[:min(len(owed), staledocs.PerChange)]
}

// WHY: Claude Code refuses the tool call on exit code 2 and shows the agent
// the reason written to stderr.
func preToolHook(cmd *cobra.Command, _ []string) error {
	h, err := readHookInput(cmd.InOrStdin())
	if err != nil {
		return err
	}
	r := string(pretool.Check(toolOf(cmd.Context(), h)))
	if h.unresolved != nil && pretool.Edits(h.ToolName) {
		r = "T2: where this edit writes can't be told from the host's path (" + h.unresolved.Error() + "), so it may be the owner's: edit the file by its plain path"
	}
	if r == "" && h.ToolName == "Bash" && pretool.Commits(h.ToolInput.Command) {
		r = beforeCommit(cmd.Context(), h.Cwd)
	}
	if r == "" && h.ToolName == "Bash" && pretool.Pushes(h.ToolInput.Command) {
		return beforePush(cmd, h.Cwd)
	}
	if r == "" {
		return nil
	}
	if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "rumblestrip: "+r); err != nil {
		return fmt.Errorf("write the hook's refusal: %w", err)
	}
	return exitCode(2)
}

// WHY: a push mustn't write origin's default branch, which git names as
// the checks take it, asked only for a line that pushes.
func toolOf(ctx context.Context, h hookInput) pretool.Tool {
	t := pretool.Tool{Name: h.ToolName, Command: h.ToolInput.Command, FilePath: h.ToolInput.FilePath, NotebookPath: h.ToolInput.NotebookPath, Dir: h.Cwd}
	if h.ToolName == "Bash" && pretool.Pushes(h.ToolInput.Command) {
		t.DefaultBranch = strings.TrimPrefix(baseOf(ctx, h.Cwd, ""), "origin/")
	}
	return t
}

func postEditHook(cmd *cobra.Command, _ []string) error {
	h, err := readHookInput(cmd.InOrStdin())
	if err != nil || !strings.HasSuffix(h.ToolInput.FilePath, ".go") {
		return err
	}
	root, err := moduleRoot(filepath.Dir(h.ToolInput.FilePath))
	if err != nil {
		return err
	}
	rel, ok := files.Rel(root, filepath.Dir(h.ToolInput.FilePath))
	if !ok {
		return fmt.Errorf("post-edit: %s is outside its module, %s", h.ToolInput.FilePath, root)
	}
	pattern := "./" + rel
	// WHY: an edit in a series can leave the package mid-change, a test
	// ahead of the code it tests or an import ahead of its use. A failure
	// there is the next edit's to fix, so the hook stays quiet, and the
	// check before the push judges the package once the agent is done.
	if !check.Compiles(cmd.Context(), root, pattern) {
		return nil
	}
	o := check.Options{Dir: root}
	return feedback(cmd.ErrOrStderr(), check.Package(cmd.Context(), o, pattern))
}

// WHY: the work leaves the machine as the merge check will judge it:
// rumblestrip check runs, with its defaults, before each push, and what
// fails refuses the push. A check that can't run refuses it too.
func beforePush(cmd *cobra.Command, dir string) error {
	o := checkDefaults()
	o.Dir = dir
	if root, err := moduleRoot(dir); err == nil {
		o.Dir = root
	}
	o.Base = baseOf(cmd.Context(), o.Dir, "")
	results, err := check.Run(cmd.Context(), o)
	if err != nil {
		if _, werr := fmt.Fprintln(cmd.ErrOrStderr(), "rumblestrip: the check before the push couldn't run: "+err.Error()); werr != nil {
			return fmt.Errorf("write the hook's refusal: %w", werr)
		}
		return exitCode(2)
	}
	return feedback(cmd.ErrOrStderr(), results)
}

// WHY: only failures are written, to stderr with code 2, the one channel
// Claude Code shows the agent; a clean run says nothing.
func feedback(stderr io.Writer, results []check.Result) error {
	var b strings.Builder
	failing := 0
	for _, r := range results {
		if r.Failed() {
			failing++
			writeResult(&b, r)
		}
	}
	if failing == 0 {
		return nil
	}
	fmt.Fprintf(&b, "rumblestrip: %s before you push. Each line says the rule and how to fix it.\n", gatesFail(failing))
	if _, err := io.WriteString(stderr, b.String()); err != nil {
		return fmt.Errorf("write the hook's feedback: %w", err)
	}
	return exitCode(2)
}

func gatesFail(n int) string {
	if n == 1 {
		return "1 gate fails; fix it"
	}
	return fmt.Sprintf("%d gates fail; fix them", n)
}

func moduleRoot(dir string) (string, error) {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("no go.mod above %s", dir)
		}
	}
}

func bypassLines(ctx context.Context, dir string) []string {
	d, err := guard.Read(ctx, dir, baseOf(ctx, dir, ""))
	if err != nil {
		return nil
	}
	var lines []string
	for _, f := range guard.Check(d) {
		if !f.NeedsApproval() && !f.PullRequestOnly() {
			lines = append(lines, fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Message))
		}
	}
	return lines
}

// WHY: what the merge check refuses outright, stopped before it enters the
// history: a bypass in the change, a secret, a key or an env file staged.
// A repository with no default branch yet has no change to read: the bypasses
// wait for the merge check. So does the size, which a branch measures with
// the branches below it in its stack.
func beforeCommit(ctx context.Context, dir string) string {
	lines := bypassLines(ctx, dir)
	leaks, err := gitleaks.Scan(ctx, dir, "--pre-commit", "--staged")
	if err != nil {
		lines = append(lines, "the staged lines couldn't be scanned for secrets: "+err.Error())
	}
	for _, l := range leaks {
		lines = append(lines, fmt.Sprintf("%s:%d: %s: %s", l.File, l.Line, l.Rule, l.Description))
	}
	if len(lines) == 0 {
		return ""
	}
	return "fix these before you commit:\n" + strings.Join(lines, "\n")
}
