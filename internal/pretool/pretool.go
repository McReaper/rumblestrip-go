// Package pretool refuses the agent's gestures that reach past Rumblestrip's
// judgement: merging, pushing to the default branch, a force push, a commit
// or a push that skips its hooks, a change to the rulesets, and an edit of
// what runs or configures the checks, but the gates file. Claude Code asks
// it before each command and edit (rumblestrip hook pre-tool). GitHub
// still refuses what slips past (ADR 14): this says so before the agent
// tries.
package pretool

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
)

// Tool is what the agent is about to do, as Claude Code's PreToolUse hook
// gives it: the tool's name and its input.
type Tool struct {
	Name         string
	Command      string // Bash's command line
	FilePath     string // the file an edit writes
	NotebookPath string // the notebook NotebookEdit writes
	Dir          string // where the agent works, which a relative path starts from
	// DefaultBranch is origin's default branch, trunk say, which a push
	// mustn't write, nor main or master: main when empty.
	DefaultBranch string
}

// Refusal says why a gesture is refused and what to do instead.
type Refusal string

// Check returns why t is refused, or "" when it is allowed.
func Check(t Tool) Refusal {
	switch {
	case t.Name == "Bash":
		return bash(t.Command, t.DefaultBranch)
	case Edits(t.Name):
		return cmp.Or(edit(t.Dir, t.FilePath), edit(t.Dir, t.NotebookPath))
	}
	return ""
}

// Edits reports whether the tool named name writes a file.
func Edits(name string) bool {
	return slices.Contains([]string{"Edit", "Write", "MultiEdit", "NotebookEdit"}, name)
}

// WHY: a line the shell can't parse runs nothing: the shell refuses it.
func bash(line, branch string) Refusal {
	found, err := commands(line)
	if err != nil {
		return ""
	}
	for _, w := range found {
		if r := command(w, branch); r != "" {
			return r
		}
	}
	return ""
}

const merging Refusal = "T2: a pull request merges by itself once its checks pass and the owner approved what is theirs: never merge it"

func command(w []string, branch string) Refusal {
	switch {
	case w[0] == "gh":
		return gh(ghCommand(w[1:]))
	case len(w) < 2 || w[0] != "git":
		return ""
	case w[1] == "commit" && (slices.Contains(w, "-n") || slices.Contains(w, "--no-verify")):
		return "T2: a commit runs its hooks: fix what they report instead of skipping them"
	case w[1] == "config" && setsHooksPath(w[2:]):
		return "T2: git runs its hooks from where the repository puts them: fix what they report instead of moving them"
	case w[1] == "push":
		return push(w[2:], branch)
	}
	return ""
}

// WHY: setting git's hooks path skips the hooks; reading or unsetting it
// gives no value after the key.
func setsHooksPath(args []string) bool {
	i := slices.IndexFunc(args, func(a string) bool { return strings.EqualFold(a, "core.hooksPath") })
	return i >= 0 && i+1 < len(args)
}

func push(args []string, branch string) Refusal {
	for _, a := range args {
		switch {
		case a == "--force" || a == "-f" || a == "--mirror" || strings.HasPrefix(a, "+"):
			return "T2: a force push rewrites what others built on: push with --force-with-lease, to your own branch"
		case a == "--all" || toDefaultBranch(a, branch):
			return "T2: the default branch changes through a pull request only: push your branch and open one"
		case a == "--no-verify":
			return "T2: a push runs its hooks: fix what they report instead of skipping them"
		}
	}
	return ""
}

// WHY: origin's default branch may be named otherwise, trunk say: main
// and master stay refused too.
func toDefaultBranch(arg, branch string) bool {
	for _, b := range []string{cmp.Or(branch, "main"), "main", "master"} {
		if arg == b || strings.HasSuffix(arg, ":"+b) || strings.HasSuffix(arg, ":refs/heads/"+b) {
			return true
		}
	}
	return false
}

// WHY: gh takes its flags anywhere, -R's value with them, so its command
// is the words that are neither.
func ghCommand(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-R" || a == "--repo":
			i++
		case !strings.HasPrefix(a, "-"):
			out = append(out, a)
		}
	}
	return out
}

var apiMerge = regexp.MustCompile(`pulls/[^/]+/merge\b`)

func gh(c []string) Refusal {
	switch {
	case len(c) >= 2 && (c[0] == "pr" || c[0] == "stack") && c[1] == "merge":
		return merging
	case len(c) >= 1 && c[0] == "api" && strings.Contains(endpoint(c[1:]), "rulesets"):
		return "T2: the rulesets are the owner's: never change them"
	case len(c) >= 1 && c[0] == "api" && apiMerge.MatchString(endpoint(c[1:])):
		return merging
	}
	return ""
}

// WHY: gh api's endpoint is its first word with a slash: a method or a
// field's value before it has none, a field after it is text.
func endpoint(words []string) string {
	if i := slices.IndexFunc(words, func(w string) bool { return strings.Contains(w, "/") }); i >= 0 {
		return words[i]
	}
	return ""
}

// WHY: what runs the checks and configures the agent is the owner's: CI,
// Rumblestrip's settings, the agent's settings, and git's hooks. A change
// to AGENTS.md or an ADR goes through a pull request the owner approves,
// so those stay editable. So does the gates file, which the owner asks
// the agent to change: the guard holds the change for them.
func edit(dir, file string) Refusal {
	rel, ok := inRepository(dir, file)
	switch {
	case !ok || rel == guard.GatesFile:
		return ""
	case rel == ".git" || strings.HasPrefix(rel, ".git/"):
		return "T2: git's own directory holds its hooks and settings, which could silence the checks: leave .git/ to git"
	}
	for _, p := range []string{".github/", ".rumblestrip/", ".claude/"} {
		if strings.HasPrefix(rel, p) {
			return Refusal("T2: " + p + " is what runs the checks or configures the agent, the owner's to change: say in your report what should change there and why")
		}
	}
	return ""
}

// WHY: a path starts from where the agent works, and reads from the root
// of the repository that holds it, its .git a directory, or a file in a
// linked worktree.
func inRepository(dir, file string) (string, bool) {
	if file == "" {
		return "", false
	}
	p := filepath.FromSlash(file)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	p = filepath.Clean(p)
	for d := filepath.Dir(p); ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return files.Rel(d, p)
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}

// Commits reports whether line commits: the moment to stop a bypass or a
// secret before it enters the history. A line that doesn't parse may.
func Commits(line string) bool {
	found, err := commands(line)
	for _, w := range found {
		if len(w) >= 2 && w[0] == "git" && w[1] == "commit" {
			return true
		}
	}
	return err != nil
}

// Pushes reports whether line pushes the agent's work, by git or gh stack:
// the moment it leaves the machine, to be checked whole. A line that
// doesn't parse may.
//
// WHY: gh stack link pushes the branches it names before it stacks them,
// and nothing for a pull request it names by number or URL. gh pr create
// pushes only through a prompt, which the agent's shell can't answer, so a
// pull request holds what a push already sent.
func Pushes(line string) bool {
	found, err := commands(line)
	for _, w := range found {
		switch {
		case len(w) >= 2 && w[0] == "git" && w[1] == "push":
			return true
		case len(w) >= 3 && w[0] == "gh" && w[1] == "stack" && slices.Contains([]string{"push", "submit", "sync"}, w[2]):
			return true
		case len(w) >= 3 && w[0] == "gh" && w[1] == "stack" && w[2] == "link" && namesABranch(w[3:]):
			return true
		}
	}
	return err != nil
}

// WHY: an argument that is neither a flag, a number nor a URL is a branch.
// A flag's value counts as one too: the check then runs, which is safe.
func namesABranch(args []string) bool {
	for _, a := range args {
		if _, err := strconv.Atoi(a); err == nil || strings.HasPrefix(a, "-") || strings.HasPrefix(a, "https://") {
			continue
		}
		return true
	}
	return false
}

var redirection = regexp.MustCompile(`[0-9]*[<>]&[0-9-]+`)

// SetupOnly reports whether line runs rumblestrip setup and nothing else,
// its output perhaps read by a filter: tail, head, grep or cat. Until setup
// has run, it is the one command the hooks let through.
//
// WHY: a second command, a substitution or a pipe into anything else would
// run unchecked beside it.
func SetupOnly(line string) bool {
	l := redirection.ReplaceAllString(line, "")
	if strings.ContainsAny(l, ";&\n`") || strings.Contains(l, "$(") || strings.Contains(l, "||") {
		return false
	}
	parts := strings.Split(l, "|")
	first := strings.Fields(parts[0])
	if len(first) < 2 || path.Base(first[0]) != "rumblestrip" || first[1] != "setup" {
		return false
	}
	for _, p := range parts[1:] {
		if w := strings.Fields(p); len(w) == 0 || !slices.Contains([]string{"tail", "head", "grep", "cat"}, w[0]) {
			return false
		}
	}
	return true
}
