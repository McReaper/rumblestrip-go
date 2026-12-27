package pretool

import (
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// WHY: a deny rule matches the command's text, so `git -C . push` slipped
// past `git push`, and a line split on ; read a commit message as a
// command. The line is parsed as the shell parses it: every simple command
// it runs, in a pipe, a list, a subshell or a substitution, behind env or
// exec, or in sh -c's script, each word as the program gets it. A line
// that doesn't parse could run anything, so it fails.
func commands(line string) ([][]string, error) {
	f, err := syntax.NewParser().Parse(strings.NewReader(line), "")
	if err != nil {
		return nil, err
	}
	var out [][]string
	syntax.Walk(f, func(n syntax.Node) bool {
		if err == nil {
			var found [][]string
			found, err = node(n)
			out = append(out, found...)
		}
		return true
	})
	return out, err
}

// WHY: an assignment, before a command or exported, can hand git config
// entries through its environment.
func node(n syntax.Node) ([][]string, error) {
	switch n := n.(type) {
	case *syntax.CallExpr:
		if len(n.Args) > 0 {
			return runs(words(n.Args))
		}
	case *syntax.Assign:
		if n.Name != nil && n.Value != nil {
			return configs([]string{n.Name.Value + "=" + literal(n.Value.Parts, false)}), nil
		}
	}
	return nil, nil
}

func words(args []*syntax.Word) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		out = append(out, literal(a.Parts, false))
	}
	return out
}

// WHY: a word reads as the program gets it, quotes and escapes removed.
// What only the run gives, a variable or a substitution, reads as nothing:
// the hook judges what the line says, and the platform still holds.
func literal(parts []syntax.WordPart, quoted bool) string {
	var b strings.Builder
	for _, p := range parts {
		switch p := p.(type) {
		case *syntax.Lit:
			b.WriteString(unescape(p.Value, quoted))
		case *syntax.SglQuoted:
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			b.WriteString(literal(p.Parts, true))
		}
	}
	return b.String()
}

// WHY: between double quotes, a backslash escapes only $, `, ", \ and a
// newline; outside quotes, any character.
func unescape(s string, quoted bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (!quoted || strings.IndexByte("$`\"\\\n", s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// WHY: a program reads as its name alone. A wrapper such as env or exec
// runs another program after options and assignments of its own, some with
// a value: that program is the first the hook reads. A shell given -c runs
// the commands of its script, eval those of its words.
func runs(w []string) ([][]string, error) {
	name := program(w[0])
	i := slices.IndexFunc(w[1:], judged)
	switch {
	case isWrapper(name) && i >= 0:
		found, err := runs(w[i+1:])
		return append(configs(w[1:i+1]), found...), err
	case isShell(name) && slices.ContainsFunc(w[1:], runsAScript):
		return script(w[1:])
	case name == "eval":
		return commands(strings.Join(w[1:], " "))
	case name == "git":
		return git(w[1:]), nil
	}
	return [][]string{append([]string{name}, w[1:]...)}, nil
}

func program(word string) string {
	return strings.TrimSuffix(path.Base(strings.ReplaceAll(word, `\`, "/")), ".exe")
}

func judged(word string) bool {
	n := program(word)
	return n == "git" || n == "gh" || n == "eval" || isShell(n) || isWrapper(n)
}

func isShell(name string) bool {
	return slices.Contains([]string{"sh", "bash", "zsh", "dash", "ksh"}, name)
}

func isWrapper(name string) bool {
	return slices.Contains([]string{"env", "command", "exec", "nohup", "nice", "time", "timeout", "sudo", "xargs"}, name)
}

// WHY: a shell runs a script given -c, alone or with other options: -ec.
func runsAScript(option string) bool {
	return strings.HasPrefix(option, "-") && !strings.HasPrefix(option, "--") && strings.Contains(option, "c")
}

// WHY: the script is the first word after -c that isn't an option. Every
// such word is parsed: an option's value or the script's argument parses
// as a command the hook doesn't read.
func script(args []string) ([][]string, error) {
	var out [][]string
	for _, a := range args[slices.IndexFunc(args, runsAScript)+1:] {
		if strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+") {
			continue
		}
		found, err := commands(a)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// WHY: git's own options come before its command, some with a value in
// the next word. -c and --config-env set a config entry, as git config
// does, so each reads as one.
func git(args []string) [][]string {
	var out [][]string
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		if !joined && i+1 < len(args) && slices.Contains([]string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--attr-source"}, name) {
			i++
			value = args[i]
		}
		if name == "-c" || name == "--config-env" {
			out = append(out, []string{"git", "config", value})
		}
	}
	return append(out, append([]string{"git"}, args[i:]...))
}

// WHY: git reads config entries from GIT_CONFIG_PARAMETERS and
// GIT_CONFIG_KEY_<n> as from -c, so each such assignment reads as git
// config.
func configs(words []string) [][]string {
	var out [][]string
	for _, w := range words {
		if name, value, ok := strings.Cut(w, "="); ok && strings.HasPrefix(name, "GIT_CONFIG") {
			out = append(out, []string{"git", "config", value})
		}
	}
	return out
}

// WHY: a git command's short options that take a value take the rest of
// their word, as -m does in -mfix, and the next word when nothing is left,
// but for those that take it attached only. A long option in longs takes
// the next word. Only options whose value git requires are listed: a value
// not consumed reads as an operand or an option, a refusal at worst, never
// a miss.
type grammar struct {
	valued, attached string
	longs            []string
}

func commitGrammar() grammar {
	return grammar{"mFcCt", "Su", []string{
		"--file", "--author", "--date", "--message", "--reedit-message", "--reuse-message", "--fixup",
		"--squash", "--trailer", "--template", "--cleanup", "--pathspec-from-file",
	}}
}

func pushGrammar() grammar {
	return grammar{"o", "", []string{"--repo", "--recurse-submodules", "--receive-pack", "--exec", "--push-option"}}
}

// WHY: git reads -fu as -f -u. After --, every word is an operand.
func options(args []string, g grammar) (shorts string, longs, operands []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return shorts, longs, append(operands, args[i+1:]...)
		case strings.HasPrefix(a, "--"):
			longs = append(longs, a)
			i += g.takesNext(a)
		case strings.HasPrefix(a, "-") && len(a) > 1:
			set, next := g.flags(a[1:])
			shorts += set
			i += next
		default:
			operands = append(operands, a)
		}
	}
	return shorts, longs, operands
}

func (g grammar) takesNext(long string) int {
	if slices.Contains(g.longs, long) {
		return 1
	}
	return 0
}

func (g grammar) flags(cluster string) (set string, next int) {
	j := strings.IndexAny(cluster, g.valued+g.attached)
	switch {
	case j < 0:
		return cluster, 0
	case j == len(cluster)-1 && strings.IndexByte(g.valued, cluster[j]) >= 0:
		return cluster[:j], 1
	}
	return cluster[:j], 0
}

// WHY: git takes a long option by any prefix no other shares, and refuses
// a shared one, so a prefix counts as the option.
func abbreviates(longs ...string) func(string) bool {
	return func(option string) bool {
		return slices.ContainsFunc(longs, func(l string) bool { return strings.HasPrefix(l, option) })
	}
}

// WHY: a refspec writes its destination, after the colon or the whole of
// it, a branch by its short name or under refs/heads/.
func toDefaultBranch(refspec string) bool {
	dst := strings.TrimPrefix(refspec[strings.LastIndex(refspec, ":")+1:], "+")
	dst = strings.TrimPrefix(dst, "refs/heads/")
	return dst == "main" || dst == "master"
}
