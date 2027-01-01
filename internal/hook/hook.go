// Package hook says what each of Claude Code's hooks tells the agent: the
// docs a change will owe when a session starts, what an edit broke, and a
// command or an edit refused before it runs (rumblestrip hook).
package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/launch"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/gitleaks"
	"github.com/McReaper/rumblestrip-go/internal/pretool"
	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

// Input is what Claude Code gives a hook: where the agent works, and the
// tool it calls, with the file it edits or the command it runs.
type Input struct {
	Cwd       string `json:"cwd"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Command      string `json:"command"`
	} `json:"tool_input"`
}

// ReadInput reads a hook's input from in.
//
// WHY: in Rumblestrip's image, the plugin's launcher mounts the repository
// at RUMBLESTRIP_ROOT, while Claude Code still gives the hook the host's
// paths, under RUMBLESTRIP_HOST_ROOT.
func ReadInput(in io.Reader) (Input, error) {
	var h Input
	if err := json.NewDecoder(in).Decode(&h); err != nil {
		return h, fmt.Errorf("read the hook's input: %w", err)
	}
	if host, root := os.Getenv("RUMBLESTRIP_HOST_ROOT"), os.Getenv("RUMBLESTRIP_ROOT"); host != "" && root != "" {
		m := hostPaths{host: host, root: root}
		h.Cwd = m.inImage(h.Cwd)
		h.ToolInput.FilePath = m.inImage(h.ToolInput.FilePath)
		h.ToolInput.NotebookPath = m.inImage(h.ToolInput.NotebookPath)
	}
	return h, nil
}

type hostPaths struct{ host, root string }

var gitBashDrive = regexp.MustCompile(`^/([a-zA-Z])(/|$)`)

// WHY: Windows spells a path with backslashes, either case of its drive
// letter, or Git Bash's /c/; a path outside the repository stays as given.
func (m hostPaths) inImage(p string) string {
	host := strings.TrimSuffix(strings.ReplaceAll(m.host, `\`, "/"), "/")
	q := strings.ReplaceAll(p, `\`, "/")
	windows := len(host) >= 2 && host[1] == ':'
	if g := gitBashDrive.FindStringSubmatch(q); windows && g != nil {
		q = g[1] + ":/" + q[len(g[0]):]
	}
	if len(q) < len(host) || len(q) > len(host) && q[len(host)] != '/' {
		return p
	}
	if prefix := q[:len(host)]; prefix == host || windows && strings.EqualFold(prefix, host) {
		return m.root + q[len(host):]
	}
	return p
}

// SessionStart is what the hook tells the agent when a session starts:
// the docs a change to the code here rereads, the oldest first; nothing
// when it owes none. A hook given no directory reads the one it runs in.
//
// WHY: what a SessionStart hook prints goes into the agent's context.
func SessionStart(ctx context.Context, h Input) string {
	if h.Cwd == "" {
		h.Cwd = "."
	}
	docs := docsOwed(ctx, h.Cwd)
	if len(docs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Rumblestrip: a change to the code here rereads these docs, the oldest first:\n")
	for _, d := range docs {
		b.WriteString("- " + d.Path + " " + d.Since() + "\n")
	}
	b.WriteString("Once your change touches the code, reread each against it, fix what no longer holds, then run rumblestrip docs reread <doc>. The Docs check holds such a change until then; a change with no code owes nothing.\n")
	return b.String()
}

// WHY: a session must start whatever git says, so a failure owes nothing
// here: the Docs gate tells the agent again before it pushes. At the start
// nothing has changed yet, so the docs come as what a change to the code
// will owe.
func docsOwed(ctx context.Context, dir string) []staledocs.Doc {
	r, err := staledocs.Status(ctx, dir, launch.Base(ctx, dir, ""))
	if err != nil {
		return nil
	}
	owed := r.Owed()
	return owed[:min(len(owed), staledocs.PerChange)]
}

// PreTool is what the hook before a tool call tells the agent when it
// refuses the call: a gesture past Rumblestrip, a commit of what the merge
// check refuses outright, or a push the check, run with defaults, fails.
// It says nothing when the call may run.
func PreTool(ctx context.Context, h Input, defaults check.Options) string {
	r := string(pretool.Check(toolOf(ctx, h)))
	if r == "" && h.ToolName == "Bash" && pretool.Commits(h.ToolInput.Command) {
		r = beforeCommit(ctx, h.Cwd)
	}
	if r == "" && h.ToolName == "Bash" && pretool.Pushes(h.ToolInput.Command) {
		return beforePush(ctx, h.Cwd, defaults)
	}
	if r == "" {
		return ""
	}
	return "rumblestrip: " + r + "\n"
}

// WHY: a push mustn't write origin's default branch, which git names as
// the checks take it, asked only for a line that pushes.
func toolOf(ctx context.Context, h Input) pretool.Tool {
	t := pretool.Tool{Name: h.ToolName, Command: h.ToolInput.Command, FilePath: h.ToolInput.FilePath, NotebookPath: h.ToolInput.NotebookPath, Dir: h.Cwd}
	if h.ToolName == "Bash" && pretool.Pushes(h.ToolInput.Command) {
		t.DefaultBranch = strings.TrimPrefix(launch.Base(ctx, h.Cwd, ""), "origin/")
	}
	return t
}

// PostEdit is what the hook after an edit of a Go file tells the agent:
// what its package breaks, by the linters and Rumblestrip's analyzers.
// It says nothing when the package passes, or doesn't compile yet.
func PostEdit(ctx context.Context, h Input) (string, error) {
	if !strings.HasSuffix(h.ToolInput.FilePath, ".go") {
		return "", nil
	}
	root, err := moduleRoot(filepath.Dir(h.ToolInput.FilePath))
	if err != nil {
		return "", err
	}
	rel, ok := files.Rel(root, filepath.Dir(h.ToolInput.FilePath))
	if !ok {
		return "", fmt.Errorf("post-edit: %s is outside its module, %s", h.ToolInput.FilePath, root)
	}
	pattern := "./" + rel
	// WHY: an edit in a series can leave the package mid-change, a test
	// ahead of the code it tests or an import ahead of its use. A failure
	// there is the next edit's to fix, so the hook stays quiet, and the
	// check before the push judges the package once the agent is done.
	if !check.Compiles(ctx, root, pattern) {
		return "", nil
	}
	o := check.Options{Dir: root, Base: launch.Base(ctx, root, ""), Lines: true}
	return feedback(check.Package(ctx, o, pattern)), nil
}

// WHY: the work leaves the machine as the merge check will judge it:
// rumblestrip check runs, with its defaults, on the lines the change adds
// or modifies, before each push, and what fails refuses the push. A check
// that can't run refuses it too.
func beforePush(ctx context.Context, dir string, o check.Options) string {
	o.Dir = dir
	if root, err := moduleRoot(dir); err == nil {
		o.Dir = root
	}
	o.Base, o.Lines = launch.Base(ctx, o.Dir, ""), true
	results, err := check.Run(ctx, o)
	if err != nil {
		return "rumblestrip: the check before the push couldn't run: " + err.Error() + "\n"
	}
	return feedback(results)
}

// WHY: only failures are said; a clean run says nothing.
func feedback(results []check.Result) string {
	var b strings.Builder
	failing := 0
	for _, r := range results {
		if r.Failed() {
			failing++
			b.WriteString(r.Lines())
		}
	}
	if failing == 0 {
		return ""
	}
	fmt.Fprintf(&b, "rumblestrip: %s before you push. Each line says the rule and how to fix it.\n", gatesFail(failing))
	return b.String()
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
	d, err := guard.Read(ctx, dir, launch.Base(ctx, dir, ""))
	if err != nil {
		return nil
	}
	var lines []string
	for _, f := range guard.Check(d) {
		if !guard.NeedsApproval(f) && !guard.PullRequestOnly(f) {
			lines = append(lines, f.String())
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
