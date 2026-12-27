// Package pretool refuses the agent's gestures that reach past Rumblestrip's
// judgement: merging, pushing to the default branch, a force push that
// could rewrite it, a commit that skips its hooks, a change to the rules,
// and an edit of what runs or configures the checks, but the gates file.
// Claude Code asks it before each command and edit (rumblestrip hook
// pre-tool); the platform still refuses what slips past, this only says so
// before the agent tries.
package pretool

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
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

func bash(line, branch string) Refusal {
	found, err := commands(line)
	if err != nil {
		return Refusal("T2: the shell can't parse this command (" + err.Error() + "), so what it runs can't be told: write it so it parses")
	}
	for _, c := range found {
		if r := command(c, branch); r != "" {
			return r
		}
	}
	return ""
}

const built Refusal = "T2: part of this command is built at run time, by a variable, a substitution or an expansion, so what it does can't be told: write it out"

func command(w []string, branch string) Refusal {
	switch {
	case strings.Contains(w[0], unknown) || len(w) >= 2 && w[0] == "git" && strings.Contains(w[1], unknown):
		return built
	case w[0] == "gh":
		return gh(w[1:])
	case w[0] == "alias":
		return "T2: an alias hides what it runs: run the command itself"
	case len(w) < 2 || w[0] != "git":
		return ""
	}
	return gitCommand(w[1], w[2:], branch)
}

func gitCommand(name string, args []string, branch string) Refusal {
	switch name {
	case "config":
		return configured(args)
	case "commit":
		return committed(args)
	case "merge", "pull":
		return merged(args)
	case "push":
		return push(args, branch)
	}
	return ""
}

func committed(args []string) Refusal {
	shorts, longs, operands := options(args, commitGrammar())
	switch {
	case builtWords(shorts, longs, operands):
		return built
	case strings.Contains(shorts, "n") || slices.ContainsFunc(longs, abbreviates("--no-verify")):
		return "T2: a commit runs its hooks: fix what they report instead of skipping them"
	}
	return ""
}

// WHY: git merge runs the hooks a commit runs, and git pull through it.
func merged(args []string) Refusal {
	shorts, longs, operands := options(args, mergeGrammar())
	switch {
	case builtWords(shorts, longs, operands):
		return built
	case slices.ContainsFunc(longs, abbreviates("--no-verify")):
		return "T2: a merge runs its hooks: fix what they report instead of skipping them"
	}
	return ""
}

// WHY: a word only the run gives may be any option or branch, but for an
// option's value, which stays a value.
func builtWords(shorts string, longs, operands []string) bool {
	named := func(long string) bool {
		name, _, _ := strings.Cut(long, "=")
		return strings.Contains(name, unknown)
	}
	return strings.Contains(shorts, unknown) || slices.ContainsFunc(longs, named) || slices.ContainsFunc(operands, hasUnknown)
}

func hasUnknown(word string) bool { return strings.Contains(word, unknown) }

var remotePush = regexp.MustCompile(`remote\..+\.(push|mirror)\b`)

// WHY: hooks moved skip the checks a commit and a push run, and another
// config file may move them. An alias names a command the hook never
// reads, and a remote's push refspec or mirror what a push writes. Setting
// such a key is refused, not reading or removing it.
func configured(args []string) Refusal {
	entry := strings.ToLower(configKey(args))
	switch {
	case strings.Contains(entry, unknown):
		return built
	case strings.Contains(entry, "hookspath"):
		return "T2: git runs its hooks from where the repository puts them: fix what they report instead of moving them"
	case strings.Contains(entry, "include"):
		return "T2: another config file may move git's hooks, add an alias or change what a push writes: leave git's config as it is"
	case strings.Contains(entry, "alias."):
		return "T2: a git alias hides what git runs: run the git command itself"
	case remotePush.MatchString(entry):
		return "T2: a remote's push refspec or mirror decides what a push writes, out of the hook's sight: name what you push on the command line"
	}
	return ""
}

// WHY: git config reads, lists or removes with --get, --list, --unset or
// their subcommands, and otherwise sets its first operand, or the one
// after set.
func configKey(args []string) string {
	_, longs, operands := options(args, grammar{"f", "", []string{"--file", "--blob", "--type", "--default", "--comment"}})
	reads := slices.ContainsFunc(longs, func(l string) bool {
		return strings.HasPrefix(l, "--get") || strings.HasPrefix(l, "--unset") || l == "--list"
	})
	switch {
	case reads || len(operands) == 0 || slices.Contains([]string{"get", "list", "unset", "remove-section", "rename-section", "edit"}, operands[0]):
		return ""
	case operands[0] == "set" && len(operands) > 1:
		return operands[1]
	}
	return operands[0]
}

// WHY: --mirror makes the remote's refs the local ones, deleting the rest,
// and --all pushes every branch, the default one with them.
func push(args []string, branch string) Refusal {
	shorts, longs, operands := options(args, pushGrammar())
	switch {
	case builtWords(shorts, longs, operands):
		return built
	case strings.Contains(shorts, "f") || slices.ContainsFunc(longs, abbreviates("--force", "--mirror")) ||
		slices.ContainsFunc(operands, func(a string) bool { return strings.HasPrefix(a, "+") }):
		return "T2: a force push rewrites what others built on: push with --force-with-lease, to your own branch"
	case slices.ContainsFunc(longs, abbreviates("--all", "--branches")) || slices.ContainsFunc(operands, toDefaultBranch(branch)):
		return "T2: the default branch changes through a pull request only: push your branch and open one"
	case slices.ContainsFunc(longs, abbreviates("--no-verify")):
		return "T2: a push runs its hooks: fix what they report instead of skipping them"
	}
	return ""
}

// WHY: what runs the checks and configures the agent is the owner's: CI,
// Rumblestrip's settings, the agent's settings. A change to AGENTS.md or an ADR
// goes through a pull request the owner approves, so those stay editable.
// So does the gates file, which the owner asks the agent to change: the
// guard holds the change for them, and CI reads the base's copy, so it
// takes effect once merged. A path the hook can't resolve may lead to
// any of them, so it is refused.
func edit(dir, file string) Refusal {
	if file == "" {
		return ""
	}
	at, rel, err := inRepository(dir, file)
	switch {
	case err != nil:
		return Refusal("T2: where an edit of " + file + " writes can't be told (" + err.Error() + "), so it may be the owner's: edit the file by a path that resolves")
	case inGitDir(at):
		return "T2: git's own directory holds its hooks and settings, which could silence the checks: leave .git/ to git"
	case rel == guard.GatesFile:
		return ""
	}
	for _, p := range []string{".github/", ".rumblestrip/", ".claude/"} {
		if strings.HasPrefix(rel, p) {
			return Refusal("T2: " + p + " is what runs the checks or configures the agent, the owner's to change: say in your report what should change there and why")
		}
	}
	return ""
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
